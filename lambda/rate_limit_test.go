package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type fakeDynamoDBClient struct {
	input *dynamodb.UpdateItemInput
	err   error
}

func (client *fakeDynamoDBClient) UpdateItem(_ context.Context, input *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	client.input = input
	return &dynamodb.UpdateItemOutput{}, client.err
}

func TestDynamoDBRateLimiterUsesHashedIPAndHourlyLimit(t *testing.T) {
	client := &fakeDynamoDBClient{}
	limiter := newDynamoDBRateLimiter(client, "contact-rate-limit", 5)
	now := time.Date(2026, time.November, 26, 12, 34, 56, 0, time.FixedZone("test", 3600))
	limiter.now = func() time.Time { return now }

	allowed, err := limiter.Allow(context.Background(), "203.0.113.8")
	if err != nil {
		t.Fatal(err)
	}
	if !allowed {
		t.Fatal("Allow() = false, want true")
	}
	if *client.input.TableName != "contact-rate-limit" {
		t.Fatalf("table = %q, want contact-rate-limit", *client.input.TableName)
	}

	windowStart := now.UTC().Truncate(time.Hour)
	expectedHash := sha256.Sum256([]byte("203.0.113.8"))
	expectedKey := fmt.Sprintf("%x#%d", expectedHash, windowStart.Unix())
	key := client.input.Key["rate_limit_key"].(*dynamodbtypes.AttributeValueMemberS).Value
	if key != expectedKey {
		t.Fatalf("rate-limit key = %q, want %q", key, expectedKey)
	}
	if client.input.ExpressionAttributeValues[":limit"].(*dynamodbtypes.AttributeValueMemberN).Value != "5" {
		t.Fatal("rate-limit condition does not use a limit of 5")
	}
}

func TestDynamoDBRateLimiterRejectsExceededLimitAndMissingIP(t *testing.T) {
	client := &fakeDynamoDBClient{err: &dynamodbtypes.ConditionalCheckFailedException{}}
	limiter := newDynamoDBRateLimiter(client, "contact-rate-limit", 5)

	allowed, err := limiter.Allow(context.Background(), "203.0.113.8")
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("Allow() = true after conditional limit failure, want false")
	}

	if _, err := limiter.Allow(context.Background(), " "); err == nil {
		t.Fatal("Allow() with missing source IP succeeded, want an error")
	}
}

func TestDynamoDBRateLimiterSurfacesStorageErrors(t *testing.T) {
	client := &fakeDynamoDBClient{err: errors.New("DynamoDB unavailable")}
	limiter := newDynamoDBRateLimiter(client, "contact-rate-limit", 5)

	if _, err := limiter.Allow(context.Background(), "203.0.113.8"); err == nil {
		t.Fatal("Allow() succeeded, want storage error")
	}
}
