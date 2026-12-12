package main

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

func TestPresignConstruction(t *testing.T) {
	t.Parallel()
	cfg := testConfiguration()
	requests, err := presign(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name        string
		request     signedRequest
		method      string
		headers     http.Header
		signedNames string
	}{
		{"download", requests.Download, http.MethodGet, http.Header{"Host": {"storage.example.test"}}, "host"},
		{"upload", requests.Upload, http.MethodPut, http.Header{"Host": {"storage.example.test"}, "X-Amz-Meta-Owner": {"recipe"}}, "host;x-amz-meta-owner"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.request.Method != tt.method {
				t.Fatalf("method = %q, want %q", tt.request.Method, tt.method)
			}
			u, err := url.Parse(tt.request.URL)
			if err != nil {
				t.Fatal(err)
			}
			if u.Scheme != "https" || u.Host != "storage.example.test" || u.Path != "/recipe-bucket/reports/hello world.txt" {
				t.Fatalf("unexpected endpoint, bucket or key: %s", u.Redacted())
			}
			if !strings.Contains(u.EscapedPath(), "hello%20world.txt") {
				t.Fatalf("key is not escaped: %s", u.EscapedPath())
			}
			q := u.Query()
			if q.Get("X-Amz-Expires") != "900" || q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-SignedHeaders") != tt.signedNames {
				t.Fatalf("unexpected signing parameters: %v", q)
			}
			date, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
			if err != nil {
				t.Fatal(err)
			}
			if !tt.request.ExpiresAt.Equal(date.Add(15 * time.Minute)) {
				t.Fatalf("expiry = %v, signing date = %v", tt.request.ExpiresAt, date)
			}
			wantCredential := "LOCAL_TEST_ONLY/" + date.Format("20060102") + "/us-east-1/s3/aws4_request"
			if q.Get("X-Amz-Credential") != wantCredential || len(q.Get("X-Amz-Signature")) != 64 {
				t.Fatalf("unexpected credentials or signature: %v", q)
			}
			if !reflect.DeepEqual(tt.request.SignedHeaders, tt.headers) {
				t.Fatalf("signed headers = %#v, want %#v", tt.request.SignedHeaders, tt.headers)
			}
		})
	}
}

func TestPresignRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		change func(*configuration)
	}{
		{"zero expiry", func(c *configuration) { c.ExpirySeconds = 0 }},
		{"negative expiry", func(c *configuration) { c.ExpirySeconds = -1 }},
		{"excessive expiry", func(c *configuration) { c.ExpirySeconds = 604801 }},
		{"invalid endpoint", func(c *configuration) { c.Endpoint = "://" }},
		{"endpoint query", func(c *configuration) { c.Endpoint += "?secret=value" }},
		{"missing key", func(c *configuration) { c.Key = "" }},
		{"missing credentials", func(c *configuration) { c.SecretKey = "" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfiguration()
			tt.change(&cfg)
			if _, err := presign(context.Background(), cfg); err == nil {
				t.Fatal("invalid configuration succeeded")
			}
		})
	}
}

func TestDescribeRejectsInvalidSignatureParameters(t *testing.T) {
	t.Parallel()
	for _, rawURL := range []string{"https://storage.example.test", "https://storage.example.test?X-Amz-Date=20260101T000000Z&X-Amz-Expires=bad"} {
		t.Run(rawURL, func(t *testing.T) {
			t.Parallel()
			if _, err := describe(&v4.PresignedHTTPRequest{URL: rawURL}); err == nil {
				t.Fatal("invalid signing parameters succeeded")
			}
		})
	}
}

func testConfiguration() configuration {
	return configuration{
		Endpoint: "https://storage.example.test", Region: "us-east-1",
		AccessKey: "LOCAL_TEST_ONLY", SecretKey: "local-test-secret-not-real",
		Bucket: "recipe-bucket", Key: "reports/hello world.txt", ExpirySeconds: 900,
		UploadMetadata: map[string]string{"owner": "recipe"},
	}
}
