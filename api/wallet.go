package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type CreateRedemptionCodeRequest struct {
	AmountMicroUSD int64 `json:"amount_micro_usd" binding:"required,gt=0"`
}

func CreateRedemptionCode(c *gin.Context) {
	var req CreateRedemptionCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	code, err := model.CreateRedemptionCode(req.AmountMicroUSD)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": code})
}

func ListRedemptionCodes(c *gin.Context) {
	codes, err := model.ListRedemptionCodes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": codes})
}

func GetMyWallet(c *gin.Context) {
	getWallet(c, c.GetInt("user_id"))
}

func GetUserWallet(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	getWallet(c, userID)
}

func getWallet(c *gin.Context, userID int) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit <= 0 || limit > 100 {
		limit = 20
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 {
		offset = 0
	}
	filter := c.Query("filter")
	if filter == "" {
		filter = c.Query("type") // backwards compatibility
	}
	if filter != "" && filter != model.WalletTransactionFilterIncome && filter != model.WalletTransactionFilterExpense && filter != model.WalletTransactionRedemption && filter != model.WalletTransactionUsage && filter != model.WalletTransactionAdminCredit {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid transaction filter"})
		return
	}

	wallet, err := model.GetWalletByUserID(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	transactions, total, err := model.ListWalletTransactions(userID, filter, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": wallet, "transactions": transactions, "total": total})
}

type RedeemRequest struct {
	Code string `json:"code" binding:"required"`
}

func RedeemCode(c *gin.Context) {
	var req RedeemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	wallet, err := model.Redeem(c.GetInt("user_id"), req.Code)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrRedemptionCodeUsed):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		case errors.Is(err, model.ErrRedemptionCodeInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": wallet})
}
