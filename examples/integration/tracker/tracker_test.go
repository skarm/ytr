package tracker_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	integration "example.com/ytr-product"
	"example.com/ytr-product/tracker"

	"github.com/skarm/ytr"
	"github.com/skarm/ytr/typed"
)

type transport func(*http.Request) (*http.Response, error)

func newAdapter(t *testing.T, roundTrip transport) tracker.Adapter {
	t.Helper()
	client, err := typed.New(ytr.Config{
		Organization: ytr.Organization{Kind: ytr.Organization360, ID: "fixture"},
		TokenSource:  ytr.OAuthToken("fixture-token"),
		HTTPClient:   &http.Client{Transport: roundTrip},
	})
	if err != nil {
		t.Fatal(err)
	}
	return tracker.Adapter{Client: client}
}

func TestIndependentProductImportsAndCallsPublicSDK(t *testing.T) {
	t.Parallel()
	var port integration.IssueClient = newAdapter(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/v3/issues/SDK-1" || r.URL.Query().Get("fields") != "key,summary" || r.Header.Get("Authorization") != "OAuth fixture-token" {
			t.Error(r.Method, r.URL, r.Header)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"key":"SDK-1","summary":"Product model","customField":false}`))}, nil
	})
	issue, err := port.GetIssue(t.Context(), "SDK-1")
	if err != nil || issue.Key != "SDK-1" || issue.Summary != "Product model" {
		t.Fatal(issue, err)
	}
}

func TestAdapterPreservesSDKErrorAndReturnsZeroIssue(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("transport unavailable")
	adapter := newAdapter(t, func(*http.Request) (*http.Response, error) {
		return nil, sentinel
	})
	issue, err := adapter.GetIssue(t.Context(), "SDK-1")
	if !errors.Is(err, sentinel) || issue != (integration.Issue{}) {
		t.Fatal(issue, err)
	}
}

func TestAdapterPropagatesCancellation(t *testing.T) {
	t.Parallel()
	adapter := newAdapter(t, func(*http.Request) (*http.Response, error) {
		t.Error("cancelled request reached transport")
		return nil, errors.New("unexpected request")
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	issue, err := adapter.GetIssue(ctx, "SDK-1")
	if !errors.Is(err, context.Canceled) || issue != (integration.Issue{}) {
		t.Fatal(issue, err)
	}
}

func TestAdapterDiscardsIssueOnTrailingJSON(t *testing.T) {
	t.Parallel()
	adapter := newAdapter(t, func(*http.Request) (*http.Response, error) {
		body := strings.NewReader(`{"key":"SDK-1","summary":"discard me"} {}`)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})
	issue, err := adapter.GetIssue(t.Context(), "SDK-1")
	if !errors.Is(err, ytr.ErrInvalidResponse) || issue != (integration.Issue{}) {
		t.Fatal(issue, err)
	}
}

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdapterRejectsUninitializedClient(t *testing.T) {
	t.Parallel()
	wrapped, err := typed.FromClient(new(ytr.Client))
	if err != nil {
		t.Fatal(err)
	}
	for _, adapter := range []tracker.Adapter{{}, {Client: new(typed.Client)}, {Client: wrapped}} {
		issue, err := adapter.GetIssue(t.Context(), "SDK-1")
		if err == nil || issue != (integration.Issue{}) {
			t.Fatal(issue, err)
		}
	}
}
