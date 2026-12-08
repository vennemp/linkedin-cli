package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"sync"
	"time"
)

type callbackResult struct {
	code string
	err  error
}

func callbackHandler(state string, result chan<- callbackResult) http.Handler {
	var completed sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != http.MethodGet || r.URL.Path != "/callback" || r.Host != "localhost:8765" {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
			http.Error(w, "OAuth state did not match. Return to the terminal.", http.StatusBadRequest)
			return
		}
		outcome := callbackResult{code: query.Get("code")}
		if query.Get("error") != "" || outcome.code == "" {
			outcome.err = errors.New("LinkedIn authorization failed or was declined. Check the app's enabled products and retry login")
		}
		completed.Do(func() { result <- outcome })
		fmt.Fprintln(w, "Return to the terminal to see the LinkedIn sign-in result.")
	})
}

func receiveCode(ctx context.Context, clientID string, output io.Writer) (string, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:8765")
	if err != nil {
		return "", fmt.Errorf("listen for LinkedIn OAuth callback: %w", err)
	}
	defer listener.Close()
	state := rand.Text()
	result := make(chan callbackResult, 1)
	server := &http.Server{
		Handler:           callbackHandler(state, result),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      5 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	serve := make(chan error, 1)
	go func() { serve <- server.Serve(listener) }()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
		}
	}()
	query := url.Values{
		"response_type": {"code"},
		"client_id":     {clientID},
		"redirect_uri":  {redirectURI},
		"state":         {state},
		"scope":         {"openid profile w_member_social"},
	}
	authorizationURL := "https://www.linkedin.com/oauth/v2/authorization?" + query.Encode()
	if err := launchAuthorization(ctx, output, authorizationURL, openBrowser); err != nil {
		return "", err
	}
	select {
	case outcome := <-result:
		return outcome.code, outcome.err
	case err := <-serve:
		return "", fmt.Errorf("serve LinkedIn OAuth callback: %w", err)
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for LinkedIn authorization: %w", ctx.Err())
	}
}

func launchAuthorization(ctx context.Context, output io.Writer, authorizationURL string, open func(context.Context, string) error) error {
	if _, err := fmt.Fprintln(output, "Opening LinkedIn in your default browser. You can also open this link manually.\n"+authorizationURL); err != nil {
		return err
	}
	openCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := open(openCtx, authorizationURL); err != nil {
		_, writeErr := fmt.Fprintln(output, "Could not launch the browser. Open the link above to continue.")
		return writeErr
	}
	return nil
}

func openBrowser(ctx context.Context, authorizationURL string) error {
	return exec.CommandContext(ctx, "/usr/bin/open", authorizationURL).Run()
}
