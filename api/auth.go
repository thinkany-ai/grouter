package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username and password are required"})
		return
	}
	user, err := model.AuthenticateUser(req.Username, req.Password)
	if errors.Is(err, model.ErrInvalidCredentials) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	token, err := model.CreateUserSession(user.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "user": user})
}

func CurrentUser(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"data": c.MustGet("current_user")})
}

func Logout(c *gin.Context) {
	if err := model.DeleteUserSession(c.GetString("session_token")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}
