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
	dsn := "host=localhost user=postgres password=postgres1234 dbname=pospom_db_new port=5432 sslmode=disable TimeZone=Europe/Moscow"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}

	// Короткие описания на английском (50–100 символов) для CLIP/SigLIP-поиска.
	// Именно они будут векторизоваться текстовым энкодером.
	enDescriptions := []string{
		"Advanced age significantly increases cardiovascular risk.",
		"Type 2 diabetes disrupts metabolism and blood sugar levels.",
		"High blood pressure requires regular daily monitoring.",
		"Smoking tobacco greatly raises the risk of many diseases.",
		"Excess body weight is a major modifiable health risk factor.",
		"Obesity is strongly linked to heart disease and joint pain.",
		"A sedentary lifestyle weakens muscles and cardiovascular health.",
		"Poor diet increases the risk of chronic metabolic diseases.",
		"Chronic stress harms the immune and nervous systems.",
		"Chronic sleep deprivation reduces recovery and concentration.",
		"Alcohol abuse damages the liver and brain cells over time.",
		"High cholesterol leads to arterial plaque buildup.",
		"Family history increases the risk of hereditary diseases.",
		"Air pollution negatively affects respiratory and heart health.",
		"Kidney disease impairs waste filtration from the blood.",
		"Asthma causes airway inflammation and breathing difficulties.",
		"Arthritis leads to joint pain and reduced mobility.",
		"Osteoporosis weakens bones and raises the fracture risk.",
		"Depression affects mood, sleep quality, and daily energy.",
		"Anemia reduces oxygen delivery to all body tissues.",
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
			Name:          fmt.Sprintf("Фактор риска №%d (%s)", i, faker.Word()),
			Description:   faker.Sentence(),
			DescriptionEn: enDescriptions[(i-1)%len(enDescriptions)], // ← используем массив
			Status:        "published",
			Age:           rand.Intn(101),
			BMI:           math.Round((16+rand.Float64()*24)*10) / 10,
			CreatedBy:     user.ID,
			PublishedAt:   &published,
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
