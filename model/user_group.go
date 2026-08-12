package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

const DefaultMarkupBPS = 10000

var ErrUserGroupInUse = errors.New("user group still has assigned users")

// UserGroup defines a caller segment. Its model list is an allow-list: users
// without a group remain unrestricted, while a grouped user can call only the
// names explicitly attached here. MarkupBPS multiplies the route selling
// price after the successful request's usage has been calculated.
type UserGroup struct {
	ID        int              `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string           `json:"name" gorm:"size:128;uniqueIndex;not null"`
	MarkupBPS int              `json:"markup_bps" gorm:"not null;default:10000"`
	Models    []UserGroupModel `json:"models" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
	UserCount int64            `json:"user_count" gorm:"->;-:migration"`
}

type UserGroupModel struct {
	ID          int       `json:"id" gorm:"primaryKey;autoIncrement"`
	UserGroupID int       `json:"user_group_id" gorm:"not null;index;uniqueIndex:idx_user_group_model"`
	ModelName   string    `json:"model_name" gorm:"size:255;not null;uniqueIndex:idx_user_group_model"`
	CreatedAt   time.Time `json:"created_at"`
}

func (UserGroup) TableName() string      { return "user_groups" }
func (UserGroupModel) TableName() string { return "user_group_models" }

func (g *UserGroup) normalize() {
	g.Name = strings.TrimSpace(g.Name)
	if g.MarkupBPS <= 0 {
		g.MarkupBPS = DefaultMarkupBPS
	}
}

func ListUserGroups() ([]UserGroup, error) {
	var groups []UserGroup
	if err := DB.Preload("Models", func(db *gorm.DB) *gorm.DB { return db.Order("model_name ASC") }).Order("name ASC").Find(&groups).Error; err != nil {
		return nil, err
	}
	for i := range groups {
		if err := DB.Model(&User{}).Where("user_group_id = ?", groups[i].ID).Count(&groups[i].UserCount).Error; err != nil {
			return nil, err
		}
	}
	return groups, nil
}

func GetUserGroupByID(id int) (*UserGroup, error) {
	var group UserGroup
	if err := DB.Preload("Models", func(db *gorm.DB) *gorm.DB { return db.Order("model_name ASC") }).First(&group, id).Error; err != nil {
		return nil, err
	}
	if err := DB.Model(&User{}).Where("user_group_id = ?", group.ID).Count(&group.UserCount).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func SaveUserGroup(group *UserGroup, modelNames []string) error {
	group.normalize()
	if group.Name == "" {
		return fmt.Errorf("user group name is required")
	}
	modelNames = normalizeGroupModelNames(modelNames)
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(group).Error; err != nil {
			return err
		}
		if err := tx.Where("user_group_id = ?", group.ID).Delete(&UserGroupModel{}).Error; err != nil {
			return err
		}
		for _, name := range modelNames {
			if err := tx.Create(&UserGroupModel{UserGroupID: group.ID, ModelName: name}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func DeleteUserGroup(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var userCount int64
		if err := tx.Model(&User{}).Where("user_group_id = ?", id).Count(&userCount).Error; err != nil {
			return err
		}
		if userCount > 0 {
			return ErrUserGroupInUse
		}
		if err := tx.Where("user_group_id = ?", id).Delete(&UserGroupModel{}).Error; err != nil {
			return err
		}
		return tx.Delete(&UserGroup{}, id).Error
	})
}

func normalizeGroupModelNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	result := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		result = append(result, name)
	}
	return result
}

// UserAccessPolicy is loaded once during session/API-key authentication and
// attached to the request context for list filtering and hard authorization.
type UserAccessPolicy struct {
	UserGroupID   int
	UserGroupName string
	MarkupBPS     int
	Restricted    bool
	AllowedModels map[string]bool
}

func (p *UserAccessPolicy) AllowsModel(name string) bool {
	return p == nil || !p.Restricted || p.AllowedModels[name]
}

func GetUserAccessPolicy(userID int) (*UserAccessPolicy, error) {
	return getUserAccessPolicy(DB, userID)
}

func getUserAccessPolicy(db *gorm.DB, userID int) (*UserAccessPolicy, error) {
	var user User
	if err := db.Select("id", "user_group_id").First(&user, userID).Error; err != nil {
		return nil, err
	}
	if user.UserGroupID == nil {
		return &UserAccessPolicy{MarkupBPS: DefaultMarkupBPS}, nil
	}
	var group UserGroup
	if err := db.Preload("Models", func(query *gorm.DB) *gorm.DB { return query.Order("model_name ASC") }).First(&group, *user.UserGroupID).Error; err != nil {
		return nil, err
	}
	policy := &UserAccessPolicy{
		UserGroupID: group.ID, UserGroupName: group.Name, MarkupBPS: normalizedGroupMarkupBPS(group.MarkupBPS),
		Restricted: true, AllowedModels: make(map[string]bool, len(group.Models)),
	}
	for _, item := range group.Models {
		policy.AllowedModels[item.ModelName] = true
	}
	return policy, nil
}

func normalizedGroupMarkupBPS(markup int) int {
	if markup <= 0 {
		return DefaultMarkupBPS
	}
	return markup
}

func ApplyUserGroupMarkup(amount int64, markupBPS int) int64 {
	if amount <= 0 {
		return 0
	}
	return (amount*int64(normalizedGroupMarkupBPS(markupBPS)) + 5000) / 10000
}
