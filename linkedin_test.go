package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mockResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestPublishRequiresApprovalOfExactPost(t *testing.T) {
	for _, allow := range []bool{false, true} {
		name := "canceled"
		if allow {
			name = "approved"
		}
		t.Run(name, func(t *testing.T) {
			const text = "First line\nSecond line with Unicode ☕"
			denied := errors.New("canceled")
			c := newLinkedInClient()
			approved := false
			posts := 0
			c.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if got := req.Header.Get("Authorization"); got != "Bearer test-token" {
					t.Fatalf("unexpected Authorization header: %q", got)
				}
				switch req.URL.Path {
				case "/v2/userinfo":
					return mockResponse(http.StatusOK, `{"sub":"member-123","name":"Test Member"}`), nil
				case "/v2/ugcPosts":
					if !approved {
						t.Fatal("sent a publish request before approval")
					}
					posts++
					if req.Method != http.MethodPost || req.Header.Get("X-Restli-Protocol-Version") != "2.0.0" {
						t.Fatal("incorrect publish request")
					}
					var body struct {
						Author          string            `json:"author"`
						Lifecycle       string            `json:"lifecycleState"`
						Visibility      map[string]string `json:"visibility"`
						SpecificContent map[string]struct {
							Commentary map[string]string `json:"shareCommentary"`
						} `json:"specificContent"`
					}
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body.Author != "urn:li:person:member-123" ||
						body.Lifecycle != "PUBLISHED" ||
						body.Visibility["com.linkedin.ugc.MemberNetworkVisibility"] != "PUBLIC" ||
						body.SpecificContent["com.linkedin.ugc.ShareContent"].Commentary["text"] != text {
						t.Fatalf("publish request did not match approved preview: %+v", body)
					}
					resp := mockResponse(http.StatusCreated, "")
					resp.Header.Set("X-RestLi-Id", "urn:li:ugcPost:123")
					return resp, nil
				default:
					t.Fatalf("unexpected request: %v", req.URL)
					return nil, nil
				}
			})

			result, err := c.publish(t.Context(), "test-token", text, "PUBLIC", func(p postPreview) error {
				if p.Member.Name != "Test Member" || p.Member.author() != "urn:li:person:member-123" ||
					p.Visibility != "PUBLIC" || p.Text != text {
					t.Fatalf("incorrect preview: %+v", p)
				}
				if !allow {
					return denied
				}
				approved = true
				return nil
			})
			if !allow {
				if !errors.Is(err, denied) || posts != 0 {
					t.Fatalf("denied approval: posts=%d, err=%v", posts, err)
				}
				return
			}
			if err != nil || posts != 1 || !result.Published || result.ID != "urn:li:ugcPost:123" || result.URL == "" {
				t.Fatalf("approved post: result=%+v, posts=%d, err=%v", result, posts, err)
			}
		})
	}
}

func TestOAuthCallbackAndExchange(t *testing.T) {
	result := make(chan callbackResult, 1)
	handler := callbackHandler("expected", result)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, redirectURI+"?state=wrong&code=forged", nil))
	if rec.Code != http.StatusBadRequest || len(result) != 0 {
		t.Fatal("callback accepted an invalid state")
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, redirectURI+"?state=expected&code=test-code", nil))
	if rec.Code != http.StatusOK || len(result) != 1 {
		t.Fatal("callback did not deliver the authorization code")
	}
	code := <-result
	if code.err != nil || code.code != "test-code" {
		t.Fatalf("incorrect callback result: %+v", code)
	}

	c := newLinkedInClient()
	c.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != c.tokenURL {
			t.Fatalf("incorrect token exchange request: %v", req)
		}
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if req.Form.Get("grant_type") != "authorization_code" ||
			req.Form.Get("code") != "test-code" ||
			req.Form.Get("redirect_uri") != redirectURI ||
			req.Form.Get("client_id") != "app" || req.Form.Get("client_secret") != "test-secret" {
			t.Fatal("incorrect token exchange fields")
		}
		return mockResponse(http.StatusOK, `{"access_token":"test-token","expires_in":3600}`), nil
	})
	session, err := c.exchange(context.Background(), "app", "test-secret", code.code)
	if err != nil || session.AccessToken != "test-token" || time.Until(session.ExpiresAt) < 59*time.Minute {
		t.Fatalf("incorrect token exchange result: %+v, %v", session, err)
	}
}

func TestPostReadsStdinWithoutChangingText(t *testing.T) {
	const text = "First line\nSecond line\n"
	body, visibility, err := parsePost([]string{"--file", "-"}, strings.NewReader(text), io.Discard)
	if err != nil || visibility != "CONNECTIONS" || body != text {
		t.Fatalf("incorrect post input: %q %s %v", body, visibility, err)
	}
}

func TestLaunchAuthorizationOpensURLAndKeepsManualFallback(t *testing.T) {
	const url = "https://www.linkedin.com/oauth/v2/authorization?client_id=test&state=state"
	for _, tc := range []struct {
		name    string
		openErr error
	}{
		{name: "opened"},
		{name: "failed", openErr: errors.New("browser unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output strings.Builder
			opened := false
			err := launchAuthorization(t.Context(), &output, url, func(_ context.Context, got string) error {
				opened = true
				if got != url {
					t.Fatalf("opened %q, want %q", got, url)
				}
				return tc.openErr
			})
			if err != nil || !opened || !strings.Contains(output.String(), url) {
				t.Fatalf("opened=%v, output=%q, err=%v", opened, output.String(), err)
			}
			if tc.openErr != nil && !strings.Contains(output.String(), "Could not launch the browser") {
				t.Fatalf("missing fallback notice in %q", output.String())
			}
		})
	}
}
