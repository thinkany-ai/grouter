package api

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

// balanceRefreshInterval is how often enabled providers' balances are
// fetched in the background.
const balanceRefreshInterval = 30 * time.Minute

// refreshProviderBalance fetches and records one provider's balance. A
// failure keeps the last known value and records why.
func refreshProviderBalance(p *model.Provider) error {
	balance, err := relay.FetchBalance(p)
	now := time.Now()
	if err != nil {
		var unsupported *relay.ErrBalanceUnsupported
		if !errors.As(err, &unsupported) {
			log.Printf("balance: provider %d (%s): %v", p.ID, p.Name, err)
		}
		return model.RecordProviderBalance(p, now, nil, "", err.Error())
	}
	return model.RecordProviderBalance(p, now, &balance.Value, balance.Unit, "")
}

// refreshBalances fetches the balance of every enabled provider in parallel.
func refreshBalances() ([]model.Provider, error) {
	providers, err := model.GetAllProviders()
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	for i := range providers {
		if providers[i].Status != 1 {
			continue
		}
		wg.Add(1)
		go func(p *model.Provider) {
			defer wg.Done()
			if err := refreshProviderBalance(p); err != nil {
				log.Printf("balance: provider %d: failed to record: %v", p.ID, err)
			}
		}(&providers[i])
	}
	wg.Wait()
	return providers, nil
}

// StartBalanceRefresher keeps provider balances current in the background.
func StartBalanceRefresher() {
	go func() {
		time.Sleep(time.Minute) // let startup settle first
		for {
			if _, err := refreshBalances(); err != nil {
				log.Printf("balance: refresh failed: %v", err)
			}
			time.Sleep(balanceRefreshInterval)
		}
	}()
}

// RefreshProviderBalance fetches one provider's balance now.
func RefreshProviderBalance(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	p, err := model.GetProviderByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "provider not found"})
		return
	}
	if err := refreshProviderBalance(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

// RefreshProviderBalances fetches every enabled provider's balance now.
func RefreshProviderBalances(c *gin.Context) {
	providers, err := refreshBalances()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	safe := make([]model.SafeProvider, 0, len(providers))
	for i := range providers {
		safe = append(safe, providers[i].Safe())
	}
	c.JSON(http.StatusOK, gin.H{"data": safe})
}
