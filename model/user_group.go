package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

const DefaultMarkupBPS = 10000

var (
	ErrUserGroupInUse     = errors.New("user group still has assigned users")
	ErrUserGroupIsDefault = errors.New("user group is the default for new users")
)

// UserGroup defines a caller segment. Its model list is an allow-list: users
// without a group remain unrestricted, while a grouped user can call only the
// names explicitly attached here. MarkupBPS multiplies the route selling
// price after the successful request's usage has been calculated.
type UserGroup struct {
	ID        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string `json:"name" gorm:"size:128;uniqueIndex;not null"`
	MarkupBPS int    `json:"markup_bps" gorm:"not null;default:10000"`
	// AllowAllModels grants every enabled route, including routes added
	// later; Models is then kept but not enforced, so turning it off restores
	// the previous allow-list.
	AllowAllModels bool             `json:"allow_all_models" gorm:"not null;default:false"`
	Models         []UserGroupModel `json:"models" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
	UserCount      int64            `json:"user_count" gorm:"->;-:migration"`
	// IsDefault marks the group new users join when created without one
	IsDefault bool `json:"is_default" gorm:"-"`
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
	if err := DB.Preload("Models", func(db *gorm.DB) *gorm.DB { return db.Order("model_name ASC") }).Order("id DESC").Find(&groups).Error; err != nil {
		return nil, err
	}
	defaultID, err := GetDefaultUserGroupID()
	if err != nil {
		return nil, err
	}
	for i := range groups {
		if err := DB.Model(&User{}).Where("user_group_id = ?", groups[i].ID).Count(&groups[i].UserCount).Error; err != nil {
			return nil, err
		}
		groups[i].IsDefault = groups[i].ID == defaultID
	}
	return groups, nil
}

func GetUserGroupByID(id int) (*UserGroup, error) {
	var group UserGroup
	if err := DB.Preload("Models", func(db *gorm.DB) *gorm.DB { return db.Order("model_name ASC") }).First(&group, id).Error; err != nil {
		return nil, err
	}
	defaultID, err := GetDefaultUserGroupID()
	if err != nil {
		return nil, err
	}
	group.IsDefault = group.ID == defaultID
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
		if defaultID, err := GetDefaultUserGroupID(); err != nil {
			return err
		} else if defaultID == id {
			return ErrUserGroupIsDefault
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
	// IsAdmin users may also call atomic models directly ("provider/model")
	// to debug channels; everyone else can only call enabled routes.
	IsAdmin       bool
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
	if err := db.Select("id", "user_group_id", "is_admin").First(&user, userID).Error; err != nil {
		return nil, err
	}
	if user.UserGroupID == nil {
		return &UserAccessPolicy{IsAdmin: user.IsAdmin, MarkupBPS: DefaultMarkupBPS}, nil
	}
	var group UserGroup
	if err := db.Preload("Models", func(query *gorm.DB) *gorm.DB { return query.Order("model_name ASC") }).First(&group, *user.UserGroupID).Error; err != nil {
		return nil, err
	}
	policy := &UserAccessPolicy{
		IsAdmin:     user.IsAdmin,
		UserGroupID: group.ID, UserGroupName: group.Name, MarkupBPS: normalizedGroupMarkupBPS(group.MarkupBPS),
		Restricted: !group.AllowAllModels, AllowedModels: make(map[string]bool, len(group.Models)),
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

// AllowListPermits reports whether a user-group allow-list covers a requested
// model name. Lists saved before models were addressed as "provider/name"
// hold bare model names, so a qualified request is also covered by its bare
// model part.
func AllowListPermits(allowed map[string]bool, name string) bool {
	if allowed[name] {
		return true
	}
	_, bare, ok := strings.Cut(name, "/")
	return ok && allowed[bare]
}

// defaultGroupName names the group created when an install has no default
// group yet. It grants every route at 1x, exactly what ungrouped users had.
const defaultGroupName = "default"

// EnsureDefaultUserGroup guarantees every user belongs to a group. Without a
// valid default it creates (or reuses) the "default" group, granting every
// route at 1x, and makes it the default; then every ungrouped user joins the
// default group. Run at startup after migrations; idempotent.
func EnsureDefaultUserGroup() error {
	return DB.Transaction(func(tx *gorm.DB) error {
		defaultID, err := GetDefaultUserGroupID()
		if err != nil {
			return err
		}
		var count int64
		if defaultID > 0 {
			if err := tx.Model(&UserGroup{}).Where("id = ?", defaultID).Count(&count).Error; err != nil {
				return err
			}
		}
		if count == 0 {
			group := UserGroup{Name: defaultGroupName, MarkupBPS: DefaultMarkupBPS, AllowAllModels: true}
			if err := tx.Where("name = ?", defaultGroupName).Attrs(group).FirstOrCreate(&group).Error; err != nil {
				return err
			}
			defaultID = group.ID
			if err := SetDefaultUserGroupID(defaultID); err != nil {
				return err
			}
		}
		return tx.Model(&User{}).Where("user_group_id IS NULL").Update("user_group_id", defaultID).Error
	})
}
