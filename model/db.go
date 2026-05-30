package model

import (
	"log"

	"github.com/grouter/grouter/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func InitDB() {
	var err error
	DB, err = gorm.Open(postgres.Open(config.C.Database.DSN), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}

	err = DB.AutoMigrate(&Channel{}, &Token{})
	if err != nil {
		log.Fatalf("failed to migrate database: %v", err)
	}
	log.Println("database connected and migrated")
}
