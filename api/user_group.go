package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"gorm.io/gorm"
)

type userGroupRequest struct {
	Name       string   `json:"name" binding:"required,max=128"`
	MarkupBPS  int      `json:"markup_bps" binding:"required,gt=0,lte=1000000"`
	ModelNames []string `json:"model_names"`
	AllowAll   bool     `json:"allow_all_models"`
	// IsDefault makes this the group new users join when created without
	// one. The current default cannot be switched off, only replaced.
	IsDefault *bool `json:"is_default"`
}

// applyDefaultGroup records a group's "default for new users" choice.
func applyDefaultGroup(groupID int, isDefault *bool) error {
	if isDefault == nil {
		return nil
	}
	if *isDefault {
		return model.SetDefaultUserGroupID(groupID)
	}
	// There is always a default group: it moves by making another group the
	// default, never by switching the current one off
	current, err := model.GetDefaultUserGroupID()
	if err != nil {
		return err
	}
	if current == groupID {
		return errDefaultGroupRequired
	}
	return nil
}

var errDefaultGroupRequired = errors.New("make another group the default instead of switching this one off")

func ListUserGroups(c *gin.Context) {
	groups, err := model.ListUserGroups()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": groups})
}

func CreateUserGroup(c *gin.Context) {
	var req userGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	group := &model.UserGroup{Name: strings.TrimSpace(req.Name), MarkupBPS: req.MarkupBPS, AllowAllModels: req.AllowAll}
	if err := model.SaveUserGroup(group, req.ModelNames); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "user group name is already in use"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := applyDefaultGroup(group.ID, req.IsDefault); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errDefaultGroupRequired) {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	saved, err := model.GetUserGroupByID(group.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": saved})
}

func UpdateUserGroupDefinition(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user group id"})
		return
	}
	group, err := model.GetUserGroupByID(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user group not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var req userGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	group.Name = strings.TrimSpace(req.Name)
	group.MarkupBPS = req.MarkupBPS
	group.AllowAllModels = req.AllowAll
	if err := model.SaveUserGroup(group, req.ModelNames); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "user group name is already in use"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := applyDefaultGroup(group.ID, req.IsDefault); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errDefaultGroupRequired) {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	saved, err := model.GetUserGroupByID(group.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func DeleteUserGroup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user group id"})
		return
	}
	if _, err := model.GetUserGroupByID(id); errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user group not found"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := model.DeleteUserGroup(id); err != nil {
		if errors.Is(err, model.ErrUserGroupInUse) {
			c.JSON(http.StatusConflict, gin.H{"error": "move users out of this group before deleting it"})
			return
		}
		if errors.Is(err, model.ErrUserGroupIsDefault) {
			c.JSON(http.StatusConflict, gin.H{"error": "choose another default group for new users before deleting this one"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}
