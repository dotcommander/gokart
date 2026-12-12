package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type configuration struct {
	Endpoint       string            `json:"endpoint"`
	Region         string            `json:"region"`
	AccessKey      string            `json:"access_key"`
	SecretKey      string            `json:"secret_key"`
	Bucket         string            `json:"bucket"`
	Key            string            `json:"key"`
	ExpirySeconds  int64             `json:"expiry_seconds"`
	UploadMetadata map[string]string `json:"upload_metadata"`
}

// signedRequest is application-owned: recipients need all four fields.
// Host appears in SignedHeaders, but HTTP clients derive it from the URL.
type signedRequest struct {
	Method        string      `json:"method"`
	URL           string      `json:"url"`
	ExpiresAt     time.Time   `json:"expires_at"`
	SignedHeaders http.Header `json:"signed_headers"`
}

type signedRequests struct {
	Download signedRequest `json:"download"`
	Upload   signedRequest `json:"upload"`
}

func presign(ctx context.Context, cfg configuration) (signedRequests, error) {
	if cfg.ExpirySeconds < 1 || cfg.ExpirySeconds > 7*24*60*60 {
		return signedRequests{}, fmt.Errorf("expiry_seconds must be between 1 and 604800")
	}
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return signedRequests{}, fmt.Errorf("endpoint must be an absolute HTTPS URL without credentials, query or fragment")
	}
	if cfg.Region == "" || cfg.AccessKey == "" || cfg.SecretKey == "" || cfg.Bucket == "" || cfg.Key == "" {
		return signedRequests{}, fmt.Errorf("region, credentials, bucket and key are required")
	}
	client := s3.NewFromConfig(aws.Config{
		Region:      cfg.Region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
	}, func(options *s3.Options) {
		options.BaseEndpoint = aws.String(cfg.Endpoint)
		options.UsePathStyle = true
	})
	signer := s3.NewPresignClient(client)
	expiry := s3.WithPresignExpires(time.Duration(cfg.ExpirySeconds) * time.Second)
	get, err := signer.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(cfg.Bucket), Key: aws.String(cfg.Key),
	}, expiry)
	if err != nil {
		return signedRequests{}, fmt.Errorf("presign download: %w", err)
	}
	put, err := signer.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(cfg.Bucket), Key: aws.String(cfg.Key), Metadata: cfg.UploadMetadata,
	}, expiry)
	if err != nil {
		return signedRequests{}, fmt.Errorf("presign upload: %w", err)
	}
	download, err := describe(get)
	if err != nil {
		return signedRequests{}, err
	}
	upload, err := describe(put)
	if err != nil {
		return signedRequests{}, err
	}
	return signedRequests{Download: download, Upload: upload}, nil
}

// Derive expiry from the signature itself, avoiding drift from a second clock read.
func describe(request *v4.PresignedHTTPRequest) (signedRequest, error) {
	parsed, err := url.Parse(request.URL)
	if err != nil {
		return signedRequest{}, fmt.Errorf("parse signed URL: %w", err)
	}
	query := parsed.Query()
	signedAt, err := time.Parse("20060102T150405Z", query.Get("X-Amz-Date"))
	if err != nil {
		return signedRequest{}, fmt.Errorf("parse signing date: %w", err)
	}
	seconds, err := strconv.ParseInt(query.Get("X-Amz-Expires"), 10, 64)
	if err != nil {
		return signedRequest{}, fmt.Errorf("parse signing expiry: %w", err)
	}
	return signedRequest{
		Method: request.Method, URL: request.URL,
		ExpiresAt:     signedAt.Add(time.Duration(seconds) * time.Second),
		SignedHeaders: request.SignedHeader.Clone(),
	}, nil
}
