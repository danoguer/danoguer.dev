package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sns"
)

func TestParseContactRequest(t *testing.T) {
	valid := ContactRequest{
		Name:    "  Ada Lovelace  ",
		Email:   "  ada@example.com  ",
		Message: "  Hello!\nI would like to connect.  ",
	}
	body, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := parseContactRequest(string(body))
	if err != nil {
		t.Fatalf("parseContactRequest() error = %v", err)
	}
	if parsed.Name != "Ada Lovelace" || parsed.Email != "ada@example.com" || parsed.Message != "Hello!\nI would like to connect." {
		t.Fatalf("parseContactRequest() = %#v, want trimmed fields", parsed)
	}
}

func TestParseContactRequestRejectsInvalidInput(t *testing.T) {
	tests := map[string]string{
		"invalid JSON":      "{",
		"empty fields":      `{"name":" ","email":"ada@example.com","message":"hello"}`,
		"invalid email":     `{"name":"Ada","email":"not-an-email","message":"hello"}`,
		"oversized name":    `{"name":"` + strings.Repeat("a", maxContactNameLength+1) + `","email":"ada@example.com","message":"hello"}`,
		"oversized message": `{"name":"Ada","email":"ada@example.com","message":"` + strings.Repeat("a", maxContactMessageLength+1) + `"}`,
		"control in name":   "{\"name\":\"Ada\\nB\",\"email\":\"ada@example.com\",\"message\":\"hello\"}",
		"oversized body":    strings.Repeat(" ", maxContactRequestBytes+1),
	}

	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := parseContactRequest(body); err == nil {
				t.Fatal("parseContactRequest() succeeded, want an error")
			}
		})
	}
}

type fakeContactRateLimiter struct {
	allowed  bool
	calls    int
	sourceIP string
}

func (limiter *fakeContactRateLimiter) Allow(_ context.Context, sourceIP string) (bool, error) {
	limiter.calls++
	limiter.sourceIP = sourceIP
	return limiter.allowed, nil
}

func setContactLimiterForTest(t *testing.T, limiter contactRateLimiter) {
	t.Helper()
	previousLimiter, previousErr := contactLimiter, initializationErr
	contactLimiter, initializationErr = limiter, nil
	t.Cleanup(func() {
		contactLimiter, initializationErr = previousLimiter, previousErr
	})
}

type fakeContactNotifier struct {
	input *sns.PublishInput
	err   error
}

func (notifier *fakeContactNotifier) Publish(_ context.Context, input *sns.PublishInput, _ ...func(*sns.Options)) (*sns.PublishOutput, error) {
	notifier.input = input
	return &sns.PublishOutput{}, notifier.err
}

func setContactNotifierForTest(t *testing.T, notifier contactNotifier) {
	t.Helper()
	previousNotifier := snsClient
	snsClient = notifier
	t.Cleanup(func() {
		snsClient = previousNotifier
	})
}

func TestHandlerPublishesContactRequestToSNS(t *testing.T) {
	t.Setenv("SNS_TOPIC_ARN", "arn:aws:sns:eu-west-1:123456789012:contact-notifications")
	limiter := &fakeContactRateLimiter{allowed: true}
	notifier := &fakeContactNotifier{}
	setContactLimiterForTest(t, limiter)
	setContactNotifierForTest(t, notifier)

	var request events.LambdaFunctionURLRequest
	if err := json.Unmarshal([]byte(`{"version":"2.0","requestContext":{"http":{"method":"POST","sourceIp":"203.0.113.8"}},"body":"{\"name\":\"Ada Lovelace\",\"email\":\"ada@example.com\",\"message\":\"Hello!\"}"}`), &request); err != nil {
		t.Fatal(err)
	}

	response, err := handler(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		t.Fatalf("handler() status = %d, want 200", response.StatusCode)
	}
	if got, want := aws.ToString(notifier.input.TopicArn), "arn:aws:sns:eu-west-1:123456789012:contact-notifications"; got != want {
		t.Fatalf("published topic ARN = %q, want %q", got, want)
	}
	if got, want := aws.ToString(notifier.input.Message), "Remitente: Ada Lovelace\nEmail: ada@example.com\n\nMensaje:\nHello!"; got != want {
		t.Fatalf("published message = %q, want %q", got, want)
	}
}

func TestHandlerRejectsNonPostMethods(t *testing.T) {
	var request events.LambdaFunctionURLRequest
	if err := json.Unmarshal([]byte(`{"version":"2.0","requestContext":{"http":{"method":"GET"}}}`), &request); err != nil {
		t.Fatal(err)
	}

	response, err := handler(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 405 {
		t.Fatalf("handler() status = %d, want 405", response.StatusCode)
	}
}

func TestHandlerRateLimitsPostRequestsBeforeParsing(t *testing.T) {
	limiter := &fakeContactRateLimiter{allowed: false}
	setContactLimiterForTest(t, limiter)

	var request events.LambdaFunctionURLRequest
	if err := json.Unmarshal([]byte(`{"version":"2.0","requestContext":{"http":{"method":"POST","sourceIp":"203.0.113.8"}}}`), &request); err != nil {
		t.Fatal(err)
	}

	response, err := handler(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 429 {
		t.Fatalf("handler() status = %d, want 429", response.StatusCode)
	}
	if limiter.calls != 1 || limiter.sourceIP != "203.0.113.8" {
		t.Fatalf("rate limiter calls/source IP = %d/%q, want 1/203.0.113.8", limiter.calls, limiter.sourceIP)
	}
}

func TestHandlerDoesNotRateLimitCorsPreflight(t *testing.T) {
	limiter := &fakeContactRateLimiter{allowed: false}
	setContactLimiterForTest(t, limiter)

	var request events.LambdaFunctionURLRequest
	if err := json.Unmarshal([]byte(`{"version":"2.0","requestContext":{"http":{"method":"OPTIONS","sourceIp":"203.0.113.8"}}}`), &request); err != nil {
		t.Fatal(err)
	}

	response, err := handler(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		t.Fatalf("handler() status = %d, want 200", response.StatusCode)
	}
	if response.Headers["Access-Control-Allow-Origin"] != "" {
		t.Fatal("handler() should leave CORS headers to the Lambda Function URL configuration")
	}
	if limiter.calls != 0 {
		t.Fatalf("rate limiter calls = %d, want 0", limiter.calls)
	}
}
