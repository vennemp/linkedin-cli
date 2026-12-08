package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const redirectURI = "http://localhost:8765/callback"

type linkedInClient struct {
	http     *http.Client
	apiURL   string
	tokenURL string
}

func newLinkedInClient() linkedInClient {
	return linkedInClient{
		http: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		apiURL:   "https://api.linkedin.com/v2",
		tokenURL: "https://www.linkedin.com/oauth/v2/accessToken",
	}
}

func (c linkedInClient) exchange(ctx context.Context, clientID, secret, code string) (session, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {clientID},
		"client_secret": {secret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return session{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return session{}, fmt.Errorf("exchange authorization code: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return session{}, fmt.Errorf("exchange authorization code: HTTP %d. Check the app credentials and redirect URL", resp.StatusCode)
	}
	var token struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := decodeResponse(resp, &token); err != nil {
		return session{}, err
	}
	if token.AccessToken == "" || token.ExpiresIn <= 0 {
		return session{}, errors.New("LinkedIn returned an incomplete access token")
	}
	return session{AccessToken: token.AccessToken, ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)}, nil
}

type profile struct {
	Subject string `json:"sub"`
	Name    string `json:"name"`
}

func (p profile) author() string {
	return "urn:li:person:" + p.Subject
}

func (c linkedInClient) profile(ctx context.Context, token string) (profile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+"/userinfo", nil)
	if err != nil {
		return profile{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return profile{}, fmt.Errorf("get LinkedIn profile: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return profile{}, apiError("get LinkedIn profile", resp.StatusCode)
	}
	var p profile
	if err := decodeResponse(resp, &p); err != nil {
		return profile{}, err
	}
	if p.Subject == "" {
		return profile{}, errors.New("LinkedIn profile is missing its subject identifier")
	}
	return p, nil
}

type postResult struct {
	Published bool   `json:"published"`
	ID        string `json:"id,omitempty"`
	URL       string `json:"url,omitempty"`
}

type postPreview struct {
	Member     profile
	Text       string
	Visibility string
}

func (c linkedInClient) publish(ctx context.Context, token, text, visibility string, approve func(postPreview) error) (postResult, error) {
	member, err := c.profile(ctx, token)
	if err != nil {
		return postResult{}, err
	}
	preview := postPreview{Member: member, Text: text, Visibility: visibility}
	if err := approve(preview); err != nil {
		return postResult{}, fmt.Errorf("publication requires Touch ID approval: %w", err)
	}

	payload := map[string]any{
		"author":         preview.Member.author(),
		"lifecycleState": "PUBLISHED",
		"specificContent": map[string]any{
			"com.linkedin.ugc.ShareContent": map[string]any{
				"shareCommentary":    map[string]string{"text": preview.Text},
				"shareMediaCategory": "NONE",
			},
		},
		"visibility": map[string]string{"com.linkedin.ugc.MemberNetworkVisibility": preview.Visibility},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return postResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL+"/ugcPosts", bytes.NewReader(body))
	if err != nil {
		return postResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return postResult{}, fmt.Errorf("publish result unknown, check LinkedIn before retrying: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return postResult{}, apiError("publish LinkedIn post", resp.StatusCode)
	}
	id := resp.Header.Get("X-RestLi-Id")
	result := postResult{Published: true, ID: id}
	if id != "" {
		result.URL = "https://www.linkedin.com/feed/update/" + url.PathEscape(id) + "/"
	}
	return result, nil
}

func decodeResponse(resp *http.Response, value any) error {
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024*1024)).Decode(value); err != nil {
		return fmt.Errorf("decode LinkedIn response: %w", err)
	}
	return nil
}

func apiError(action string, status int) error {
	switch status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%s (HTTP %d): %w", action, status, errNoSession)
	case http.StatusForbidden:
		return fmt.Errorf("%s (HTTP %d): check the app's Products and OAuth scopes, then sign in again", action, status)
	default:
		return fmt.Errorf("%s (HTTP %d)", action, status)
	}
}
