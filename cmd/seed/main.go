package main

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"time"

	"github.com/go-faker/faker/v4"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"web_backend/internal/app/repository"
)

func main() {
	dsn := "host=localhost user=postgres password=postgres1234 dbname=pospom_db port=5432 sslmode=disable TimeZone=Europe/Moscow"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}

	var user repository.User
	if err := db.First(&user).Error; err != nil {
		log.Fatal("в БД нет пользователей: сначала зарегистрируйтесь")
	}

	const total = 100000
	const batchSize = 1000
	batch := make([]repository.RiskFactor, 0, batchSize)

	for i := 1; i <= total; i++ {
		published := time.Now().Add(-time.Duration(rand.Intn(365*24)) * time.Hour)
		batch = append(batch, repository.RiskFactor{
			Name:        fmt.Sprintf("Фактор риска №%d (%s)", i, faker.Word()),
			Description: faker.Sentence(),
			Status:      "published",
			Age:         rand.Intn(101),
			BMI:         math.Round((16+rand.Float64()*24)*10) / 10,
			CreatedBy:   user.ID,
			PublishedAt: &published,
		})
		if len(batch) == batchSize {
			if err := db.Create(&batch).Error; err != nil {
				log.Printf("ошибка вставки: %v", err)
			}
			batch = batch[:0]
		}
	}
	log.Println("готово")
}
