package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const maxPostBytes = 64 * 1024

const (
	appAccount     = "linkedin-app-profile"
	sessionAccount = "linkedin-oauth-session"
)

var errCredentialNotFound = errors.New("credential is missing from macOS Keychain")
var errNoSession = errors.New("run linkedin-cli login to connect your LinkedIn account")

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "linkedin-cli:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	const usage = `Usage: linkedin-cli <command>

  article    Prepare a LinkedIn article with inline images
  configure  Save LinkedIn app credentials in macOS Keychain
  login      Authorize your LinkedIn account in a browser
  me         Show the connected profile as JSON
  post       Review and publish a text post with Touch ID
  logout     Remove your local LinkedIn session
`
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(stdout, usage)
		return err
	}

	client := newLinkedInClient()
	switch args[0] {
	case "article":
		return article(ctx, args[1:], stdin, stdout, stderr)
	case "configure":
		return configure(args[1:], stdout, stderr)
	case "login", "me", "logout":
		if len(args) != 1 {
			return fmt.Errorf("usage: linkedin-cli %s", args[0])
		}
		switch args[0] {
		case "login":
			if !nativeSupported {
				return errors.New("LinkedIn login requires macOS and a build with cgo enabled")
			}
			app, err := loadAppCredentials()
			if err != nil {
				return err
			}
			doLogin, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			code, err := receiveCode(doLogin, app.ClientID, stderr)
			if err != nil {
				return err
			}
			session, err := client.exchange(ctx, app.ClientID, app.ClientSecret, code)
			if err != nil {
				return err
			}
			member, err := client.profile(ctx, session.AccessToken)
			if err != nil {
				return err
			}
			if err := storeSession(session); err != nil {
				return err
			}
			return json.NewEncoder(stdout).Encode(member)
		case "me":
			session, err := loadSession()
			if err != nil {
				return err
			}
			member, err := client.profile(ctx, session.AccessToken)
			if err != nil {
				return err
			}
			return json.NewEncoder(stdout).Encode(member)
		case "logout":
			return deleteCredential(sessionAccount)
		}
	case "post":
		body, visibility, err := parsePost(args[1:], stdin, stderr)
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
		session, err := loadSession()
		if err != nil {
			return err
		}
		result, err := client.publish(ctx, session.AccessToken, body, visibility, approvePost)
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(result)
	default:
		return fmt.Errorf("unknown command %q (see linkedin-cli help)", args[0])
	}
	return nil
}

type appCredentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func configure(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("configure", flag.ContinueOnError)
	flags.SetOutput(stderr)
	clientID := flags.String("client-id", "", "Client ID from the LinkedIn Developer Portal")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	id := strings.TrimSpace(*clientID)
	if flags.NArg() != 0 || id == "" {
		return errors.New("usage: linkedin-cli configure --client-id <id>")
	}
	secret, err := promptClientSecret()
	if err != nil {
		return err
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return errors.New("the LinkedIn client secret is required")
	}
	data, err := json.Marshal(appCredentials{ClientID: id, ClientSecret: secret})
	if err != nil {
		return err
	}
	defer clear(data)
	if err := writeCredential(appAccount, data); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "Saved the LinkedIn app profile in macOS Keychain.")
	return err
}

func loadAppCredentials() (appCredentials, error) {
	id := strings.TrimSpace(os.Getenv("LINKEDIN_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("LINKEDIN_CLIENT_SECRET"))
	if id != "" || secret != "" {
		if id == "" || secret == "" {
			return appCredentials{}, errors.New("set both LINKEDIN_CLIENT_ID and LINKEDIN_CLIENT_SECRET, or unset both to use Keychain")
		}
		return appCredentials{ClientID: id, ClientSecret: secret}, nil
	}
	data, err := readCredential(appAccount)
	if errors.Is(err, errCredentialNotFound) {
		return appCredentials{}, errors.New("save the LinkedIn app profile with linkedin-cli configure --client-id <id>")
	}
	if err != nil {
		return appCredentials{}, err
	}
	defer clear(data)
	var app appCredentials
	if json.Unmarshal(data, &app) != nil || app.ClientID == "" || app.ClientSecret == "" {
		return appCredentials{}, errors.New("the saved LinkedIn app profile is invalid, run linkedin-cli configure again")
	}
	return app, nil
}

func parsePost(args []string, stdin io.Reader, stderr io.Writer) (string, string, error) {
	flags := flag.NewFlagSet("post", flag.ContinueOnError)
	flags.SetOutput(stderr)
	text := flags.String("text", "", "Text to post")
	file := flags.String("file", "", "Read text from a file, or use - for stdin")
	visibility := flags.String("visibility", "connections", "connections or public")
	if err := flags.Parse(args); err != nil {
		return "", "", err
	}
	if flags.NArg() != 0 || (*text == "") == (*file == "") {
		return "", "", errors.New("provide either --text or --file")
	}
	if *visibility != "connections" && *visibility != "public" {
		return "", "", errors.New("--visibility must be connections or public")
	}

	body := *text
	if *file != "" {
		reader := stdin
		if *file != "-" {
			f, err := os.Open(*file)
			if err != nil {
				return "", "", err
			}
			defer f.Close()
			reader = f
		}
		value, err := io.ReadAll(io.LimitReader(reader, maxPostBytes+1))
		if err != nil {
			return "", "", fmt.Errorf("read post text: %w", err)
		}
		body = string(value)
	}
	if len(body) > maxPostBytes || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", "", errors.New("post text must be valid UTF-8, contain no NUL bytes, and fit within 64 KiB")
	}
	if strings.TrimSpace(body) == "" {
		return "", "", errors.New("post text is empty")
	}
	return body, strings.ToUpper(*visibility), nil
}

type session struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func storeSession(s session) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	defer clear(data)
	return writeCredential(sessionAccount, data)
}

func loadSession() (session, error) {
	data, err := readCredential(sessionAccount)
	if errors.Is(err, errCredentialNotFound) {
		return session{}, errNoSession
	}
	if err != nil {
		return session{}, err
	}
	defer clear(data)
	var s session
	if json.Unmarshal(data, &s) != nil || s.AccessToken == "" || !time.Now().Before(s.ExpiresAt) {
		return session{}, fmt.Errorf("LinkedIn session is expired or invalid: %w", errNoSession)
	}
	return s, nil
}
