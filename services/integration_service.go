package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"

	"go-microservice/models"
)

type S3Config struct {
	Endpoint   string
	Bucket     string
	Region     string
	AccessKey  string
	SecretKey  string
	Secure     bool
	WebhookURL string
}

type IntegrationService struct {
	s3         *minio.Client
	bucket     string
	region     string
	webhookURL string
	webhook    *http.Client
}

func NewIntegrationService(config S3Config) (*IntegrationService, error) {
	if err := s3utils.CheckValidBucketNameStrict(config.Bucket); err != nil {
		return nil, fmt.Errorf("invalid S3 bucket: %w", err)
	}
	if config.WebhookURL != "" {
		u, err := url.Parse(config.WebhookURL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, errors.New("NOTIFICATION_WEBHOOK_URL must be an HTTP(S) URL without user info")
		}
	}
	client, err := minio.New(config.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""),
		Secure:       config.Secure,
		Region:       config.Region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("configure S3 client: %w", err)
	}
	return &IntegrationService{
		s3: client, bucket: config.Bucket, region: config.Region, webhookURL: config.WebhookURL,
		webhook: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (s *IntegrationService) EnsureBucket(ctx context.Context) error {
	exists, err := s.s3.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("check bucket %q: %w", s.bucket, err)
	}
	if exists {
		return nil
	}
	err = s.s3.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{Region: s.region})
	if err != nil && minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
		return fmt.Errorf("create bucket %q: %w", s.bucket, err)
	}
	return nil
}

func (s *IntegrationService) CheckBucket(ctx context.Context) (string, error) {
	exists, err := s.s3.BucketExists(ctx, s.bucket)
	if err != nil {
		return s.bucket, err
	}
	if !exists {
		return s.bucket, errors.New("event bucket is missing")
	}
	return s.bucket, nil
}

func (s *IntegrationService) ArchiveAudit(ctx context.Context, event models.UserEvent) error {
	return s.putEvent(ctx, "audit/", event)
}

func (s *IntegrationService) SendNotification(ctx context.Context, event models.UserEvent) error {
	if s.webhookURL == "" {
		return s.putEvent(ctx, "notifications/", event)
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.webhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build webhook request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", event.ID)

	resp, err := s.webhook.Do(req)
	if err != nil {
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			return requestErr.Err
		}
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %d", resp.StatusCode)
	}
	return nil
}

func (s *IntegrationService) putEvent(ctx context.Context, prefix string, event models.UserEvent) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = s.s3.PutObject(ctx, s.bucket, prefix+event.ID+".json",
		bytes.NewReader(body), int64(len(body)),
		minio.PutObjectOptions{ContentType: "application/json", DisableMultipart: true})
	return err
}
