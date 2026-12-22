package repository

import (
	"context"
	"fmt"
	"mime/multipart"
	"path/filepath"
	"strconv"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type Repository struct {
	db          *gorm.DB
	MinioClient *minio.Client
	MinioBucket string
	RedisClient *redis.Client
}

func NewRepository() (*Repository, error) {
	dsn := "host=localhost user=postgres password=postgres1234 dbname=pospom_db_new port=5432 sslmode=disable TimeZone=Europe/Moscow"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	err = db.AutoMigrate(&User{}, &RiskFactor{}, &Like{})
	if err != nil {
		return nil, fmt.Errorf("failed to migrate database: %w", err)
	}

	minioClient, err := minio.New("localhost:9002", &minio.Options{
		Creds:  credentials.NewStaticV4("admin", "admin123", ""),
		Secure: false,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to minio: %w", err)
	}

	ctx := context.Background()
	bucketName := "pospom-media"
	err = minioClient.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
	if err != nil {
		exists, errExist := minioClient.BucketExists(ctx, bucketName)
		if errExist != nil || !exists {
			return nil, fmt.Errorf("failed to create/check minio bucket: %w", err)
		}
	}

	redisClient := redis.NewClient(&redis.Options{
		Addr:     "localhost:6379",
		Password: "",
		DB:       0,
	})
	if err := redisClient.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	return &Repository{
		db:          db,
		MinioClient: minioClient,
		MinioBucket: bucketName,
		RedisClient: redisClient,
	}, nil
}

type User struct {
	ID               uint         `gorm:"primaryKey"`
	Name             string       `gorm:"size:100;not null"`
	Email            string       `gorm:"size:255;unique;not null"`
	Password         string       `gorm:"size:128;not null"`
	LikedRiskFactors []RiskFactor `gorm:"many2many:likes;"`
}

type RiskFactor struct {
	ID             uint   `gorm:"primaryKey"`
	Name           string `gorm:"size:255;not null"`
	Description    string `gorm:"type:text"`
	DescriptionEn  string `gorm:"type:text;default:''"` // ← НОВОЕ ПОЛЕ
	Status         string `gorm:"size:20;not null;default:'draft'"`
	ImageURL       string `gorm:"size:500"`
	VideoURL       string `gorm:"size:500"`
	Age            int
	BMI            float64
	RiskPercentage float64
	CreatedAt      time.Time `gorm:"autoCreateTime"`
	CreatedBy      uint
	PublishedAt    *time.Time
	LikedBy        []User `gorm:"many2many:likes;"`
}

type Like struct {
	ID           uint      `gorm:"primaryKey"`
	UserID       uint      `gorm:"not null"`
	RiskFactorID uint      `gorm:"not null"`
	CreatedAt    time.Time `gorm:"autoCreateTime"`
}

func (r *Repository) GetRiskFactors(maxAge *int) ([]RiskFactor, error) {
	var factors []RiskFactor
	query := r.db.Preload("LikedBy").Where("status = ? AND status != ?", "published", "deleted")
	if maxAge != nil {
		query = query.Where("age <= ?", *maxAge)
	}
	err := query.Find(&factors).Error
	return factors, err
}

func (r *Repository) GetRiskFactor(id int) (RiskFactor, error) {
	var factor RiskFactor
	err := r.db.Preload("LikedBy").Where("status != ?", "deleted").First(&factor, id).Error
	return factor, err
}

func (r *Repository) GetNextRiskFactor(currentID int) (RiskFactor, error) {
	var factor RiskFactor
	err := r.db.Preload("LikedBy").
		Where("id > ? AND status = ? AND status != ?", currentID, "published", "deleted").
		Order("id ASC").
		First(&factor).Error
	if err != nil {
		err = r.db.Preload("LikedBy").
			Where("status = ? AND status != ?", "published", "deleted").
			Order("id ASC").
			First(&factor).Error
	}
	return factor, err
}

func (r *Repository) GetPrevRiskFactor(currentID int) (RiskFactor, error) {
	var factor RiskFactor
	err := r.db.Preload("LikedBy").
		Where("id < ? AND status = ? AND status != ?", currentID, "published", "deleted").
		Order("id DESC").
		First(&factor).Error
	if err != nil {
		err = r.db.Preload("LikedBy").
			Where("status = ? AND status != ?", "published", "deleted").
			Order("id DESC").
			First(&factor).Error
	}
	return factor, err
}

func (r *Repository) GetDraft(userID uint) (RiskFactor, error) {
	var factor RiskFactor
	err := r.db.Preload("LikedBy").Where("status = ? AND created_by = ?", "draft", userID).First(&factor).Error
	return factor, err
}

func (r *Repository) CreateRiskFactor(factor *RiskFactor) error {
	return r.db.Create(factor).Error
}

func (r *Repository) UpdateRiskFactor(id uint, updates map[string]interface{}) error {
	return r.db.Model(&RiskFactor{}).Where("id = ?", id).Updates(updates).Error
}

func (r *Repository) DeleteRiskFactorSQL(id int, userID uint) error {
	return r.db.Model(&RiskFactor{}).Where("id = ? AND created_by = ?", id, userID).Update("status", "deleted").Error
}

func (r *Repository) PublishRiskFactor(id int, userID uint, description, descriptionEn string, age int, bmi float64) error {
	now := time.Now()
	result := r.db.Model(&RiskFactor{}).
		Where("id = ? AND created_by = ? AND status = ?", id, userID, "draft").
		Updates(map[string]interface{}{
			"status":         "published",
			"description":    description,
			"description_en": descriptionEn,
			"age":            age,
			"bmi":            bmi,
			"published_at":   &now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("услуга не найдена, уже опубликована или нет прав")
	}
	return nil
}

func (r *Repository) AddLike(riskFactorID uint, userID uint) error {
	var count int64
	r.db.Model(&Like{}).Where("risk_factor_id = ? AND user_id = ?", riskFactorID, userID).Count(&count)
	if count > 0 {
		return nil
	}
	return r.db.Create(&Like{UserID: userID, RiskFactorID: riskFactorID}).Error
}

func (r *Repository) RemoveLike(riskFactorID uint, userID uint) error {
	return r.db.Where("risk_factor_id = ? AND user_id = ?", riskFactorID, userID).Delete(&Like{}).Error
}

func (r *Repository) CreateUser(user *User) error {
	return r.db.Create(user).Error
}

func (r *Repository) UploadToMinio(fileHeader *multipart.FileHeader) (string, error) {
	file, err := fileHeader.Open()
	if err != nil {
		return "", fmt.Errorf("ошибка открытия файла: %w", err)
	}
	defer file.Close()

	ext := filepath.Ext(fileHeader.Filename)
	filename := fmt.Sprintf("%s%s", uuid.New().String(), ext)
	contentType := fileHeader.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	_, err = r.MinioClient.PutObject(
		context.Background(),
		r.MinioBucket,
		filename,
		file,
		fileHeader.Size,
		minio.PutObjectOptions{ContentType: contentType},
	)
	if err != nil {
		return "", fmt.Errorf("ошибка загрузки в MinIO: %w", err)
	}
	return filename, nil
}

func (r *Repository) GetUserByEmail(email string) (*User, error) {
	var user User
	err := r.db.Where("email = ?", email).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func (r *Repository) CheckPassword(hashedPassword, password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
	return err == nil
}

func (r *Repository) AddToBlacklist(ctx context.Context, token string, expiration time.Duration) error {

	return r.RedisClient.Set(ctx, "blacklist:"+token, "1", expiration).Err()
}

func (r *Repository) IsBlacklisted(ctx context.Context, token string) (bool, error) {
	val, err := r.RedisClient.Get(ctx, "blacklist:"+token).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return val == "1", nil
}

// ---------- Пагинация ----------

func (r *Repository) GetRiskFactorsPage(maxAge *int, limit, offset int) ([]RiskFactor, int64, error) {
	base := r.db.Model(&RiskFactor{}).Where("status = ?", "published")
	if maxAge != nil {
		base = base.Where("age <= ?", *maxAge)
	}

	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var factors []RiskFactor
	err := base.Session(&gorm.Session{}).
		Preload("LikedBy").
		Order("id ASC").
		Limit(limit).Offset(offset).
		Find(&factors).Error
	return factors, total, err
}

// ---------- Лента в Redis ----------

const feedSize = 100
const feedTTL = 24 * time.Hour

func feedKey(sid string) string  { return "feed:" + sid }
func batchKey(sid string) string { return "feed:batch:" + sid }

func (r *Repository) BuildFeed(ctx context.Context, sid string) error {
	var ids []uint
	err := r.db.Model(&RiskFactor{}).
		Where("status = ?", "published").
		Order("random()").Limit(feedSize).
		Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return err
	}
	vals := make([]interface{}, len(ids))
	for i, id := range ids {
		vals[i] = id
	}
	pipe := r.RedisClient.TxPipeline()
	pipe.Del(ctx, feedKey(sid))
	pipe.RPush(ctx, feedKey(sid), vals...)
	pipe.Expire(ctx, feedKey(sid), feedTTL)
	pipe.Incr(ctx, batchKey(sid))
	pipe.Expire(ctx, batchKey(sid), feedTTL)
	_, err = pipe.Exec(ctx)
	return err
}

func (r *Repository) GetRandomFeed(ctx context.Context, sid string, forceNew bool) ([]RiskFactor, int, error) {
	exists, err := r.RedisClient.Exists(ctx, feedKey(sid)).Result()
	if err != nil {
		return nil, 0, err
	}
	if forceNew || exists == 0 {
		if err := r.BuildFeed(ctx, sid); err != nil {
			return nil, 0, err
		}
	}

	strIDs, err := r.RedisClient.LRange(ctx, feedKey(sid), 0, -1).Result()
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uint, 0, len(strIDs))
	for _, s := range strIDs {
		n, _ := strconv.ParseUint(s, 10, 64)
		ids = append(ids, uint(n))
	}

	var factors []RiskFactor
	if len(ids) > 0 {
		if err := r.db.Preload("LikedBy").
			Where("id IN ? AND status = ?", ids, "published").
			Find(&factors).Error; err != nil {
			return nil, 0, err
		}
	}
	byID := make(map[uint]RiskFactor, len(factors))
	for _, f := range factors {
		byID[f.ID] = f
	}
	ordered := make([]RiskFactor, 0, len(ids)) // порядок как в Redis = порядковые номера
	for _, id := range ids {
		if f, ok := byID[id]; ok {
			ordered = append(ordered, f)
		}
	}
	batch, _ := r.RedisClient.Get(ctx, batchKey(sid)).Int()
	return ordered, batch, nil
}
