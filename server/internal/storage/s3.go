package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

type S3Storage struct {
	client *s3.Client
	bucket string
	region string
}

// NewS3Storage uses the default AWS credential chain (instance role, env, shared config).
// Static keys are used only when both accessKey and secretKey are explicitly provided.
func NewS3Storage(accessKey, secretKey, region, bucket string) (*S3Storage, error) {
	opts := []func(*config.LoadOptions) error{config.WithRegion(region)}
	if accessKey != "" && secretKey != "" {
		opts = append(opts, config.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(accessKey, secretKey, os.Getenv("AWS_SESSION_TOKEN")),
		))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("unable to load SDK config: %w", err)
	}

	return &S3Storage{
		client: s3.NewFromConfig(cfg),
		bucket: bucket,
		region: region,
	}, nil
}

// UploadImage stores an image. ext is a trusted extension derived from the detected content
// type (including the leading dot); contentType is the detected MIME type.
// file must be seekable (the SDK needs it to sign and retry); size is its exact length.
func (s *S3Storage) UploadImage(ctx context.Context, file io.ReadSeeker, size int64, ext string, contentType string) (string, error) {
	uniqueFilename := fmt.Sprintf("avatars/%s-%d%s", uuid.New().String(), time.Now().Unix(), ext)

	// Без ACL: доступ контролируется через bucket policy
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(uniqueFilename),
		Body:          file,
		ContentLength: aws.Int64(size),
		ContentType:   aws.String(contentType),
		CacheControl:  aws.String("public, max-age=31536000, immutable"),
	})
	if err != nil {
		return "", fmt.Errorf("failed to upload file to S3: %w", err)
	}

	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", s.bucket, s.region, uniqueFilename), nil
}
