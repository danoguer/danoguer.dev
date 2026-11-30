package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	maxContactRequestsPerHour = 5
	contactRateLimitWindow    = time.Hour
	contactRateLimitTTL       = 24 * time.Hour
)

type dynamoDBAPI interface {
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

type contactRateLimiter interface {
	Allow(context.Context, string) (bool, error)
}

type dynamoDBRateLimiter struct {
	client    dynamoDBAPI
	tableName string
	limit     int
	now       func() time.Time
}

func newDynamoDBRateLimiter(client dynamoDBAPI, tableName string, limit int) *dynamoDBRateLimiter {
	return &dynamoDBRateLimiter{
		client:    client,
		tableName: tableName,
		limit:     limit,
		now:       time.Now,
	}
}

func (limiter *dynamoDBRateLimiter) Allow(ctx context.Context, sourceIP string) (bool, error) {
	sourceIP = strings.TrimSpace(sourceIP)
	if sourceIP == "" {
		return false, errors.New("client source IP is missing")
	}

	windowStart := limiter.now().UTC().Truncate(contactRateLimitWindow)
	windowEnd := windowStart.Add(contactRateLimitWindow)
	ipHash := sha256.Sum256([]byte(sourceIP))
	key := fmt.Sprintf("%x#%d", ipHash, windowStart.Unix())

	_, err := limiter.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &limiter.tableName,
		Key: map[string]dynamodbtypes.AttributeValue{
			"rate_limit_key": &dynamodbtypes.AttributeValueMemberS{Value: key},
		},
		UpdateExpression:    aws.String("SET #expires_at = if_not_exists(#expires_at, :expires_at) ADD #request_count :one"),
		ConditionExpression: aws.String("attribute_not_exists(#request_count) OR #request_count < :limit"),
		ExpressionAttributeNames: map[string]string{
			"#expires_at":    "expires_at",
			"#request_count": "request_count",
		},
		ExpressionAttributeValues: map[string]dynamodbtypes.AttributeValue{
			":expires_at": &dynamodbtypes.AttributeValueMemberN{Value: fmt.Sprintf("%d", windowEnd.Add(contactRateLimitTTL).Unix())},
			":limit":      &dynamodbtypes.AttributeValueMemberN{Value: fmt.Sprintf("%d", limiter.limit)},
			":one":        &dynamodbtypes.AttributeValueMemberN{Value: "1"},
		},
	})
	if err != nil {
		var limitExceeded *dynamodbtypes.ConditionalCheckFailedException
		if errors.As(err, &limitExceeded) {
			return false, nil
		}
		return false, fmt.Errorf("increment contact rate limit: %w", err)
	}

	return true, nil
}
