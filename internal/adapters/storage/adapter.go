package storage

import (
	"context"
	"io"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"mrta/api-service/internal/adapters"
)

// Adapter connects to MinIO / S3-compatible object storage using minio-go/v7.
type Adapter struct {
	client *minio.Client
	bucket string
	cb     *adapters.CircuitBreaker
}

func NewAdapter(endpoint, accessKey, secretKey, bucket string, useSSL bool) (*Adapter, error) {
	if endpoint == "" {
		return &Adapter{
			bucket: bucket,
			cb:     adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
		}, nil
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, err
	}
	return &Adapter{
		client: client,
		bucket: bucket,
		cb:     adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}, nil
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.client == nil {
		return "degraded"
	}
	hCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := a.client.ListBuckets(hCtx); err != nil {
		return "down"
	}
	return "ok"
}

func (a *Adapter) EnsureBucket(ctx context.Context) error {
	if a.client == nil || a.bucket == "" {
		return nil
	}
	exists, err := a.client.BucketExists(ctx, a.bucket)
	if err != nil {
		return err
	}
	if !exists {
		return a.client.MakeBucket(ctx, a.bucket, minio.MakeBucketOptions{})
	}
	return nil
}

func (a *Adapter) GetObject(ctx context.Context, objectKey string) (io.ReadCloser, error) {
	if a.client == nil || !a.cb.Allow() {
		return nil, adapters.ErrCircuitOpen
	}
	obj, err := a.client.GetObject(ctx, a.bucket, objectKey, minio.GetObjectOptions{})
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	a.cb.RecordSuccess()
	return obj, nil
}

func (a *Adapter) PutObject(ctx context.Context, objectKey string, r io.Reader, size int64, contentType string) error {
	if a.client == nil || !a.cb.Allow() {
		return adapters.ErrCircuitOpen
	}
	if err := a.EnsureBucket(ctx); err != nil {
		a.cb.RecordFailure()
		return err
	}
	_, err := a.client.PutObject(ctx, a.bucket, objectKey, r, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		a.cb.RecordFailure()
		return err
	}
	a.cb.RecordSuccess()
	return nil
}
