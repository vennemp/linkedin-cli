# linkedin-cli

A macOS CLI for posting text to your personal LinkedIn profile. Each post opens a native preview of the account, audience, and full text, then requires Touch ID. The CLI keeps the delegated access token in macOS Keychain.

## Set up LinkedIn

1. Create an app in the [LinkedIn Developer Portal](https://www.linkedin.com/developers/apps).
2. Under **Products**, add **Share on LinkedIn** and **Sign in with LinkedIn using OpenID Connect**. The CLI requests `w_member_social`, `openid`, and `profile`.
3. Under **Auth**, add `http://localhost:8765/callback` to **Authorized redirect URLs for your app**. The CLI listens on your Mac during login.

## Build and log in

Install Go 1.24 or newer and the macOS Command Line Tools. Build with cgo so the binary can use AppKit, LocalAuthentication, and Keychain.

```sh
CGO_ENABLED=1 go build -o linkedin-cli .
export LINKEDIN_CLIENT_ID='your-app-client-id'
printf 'LinkedIn client secret: '
read -rs LINKEDIN_CLIENT_SECRET
printf '\n'
export LINKEDIN_CLIENT_SECRET
./linkedin-cli login
unset LINKEDIN_CLIENT_SECRET
```

Open the URL shown by `login`, sign in, and authorize the app. Use `./linkedin-cli me` to check which profile is connected. Run `login` again when the token expires. `./linkedin-cli logout` removes the local session from Keychain.

## Preview and publish

```sh
./linkedin-cli post --text 'Hello, LinkedIn!'
./linkedin-cli post --file announcement.txt --visibility public
cat announcement.txt | ./linkedin-cli post --file -
```

Edit the text file before calling `post`. LinkedIn’s [post creation API](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/post-api-schema) accepts `PUBLISHED` on create. A file can hold your draft before publishing.

The default audience is first-degree connections. Choose **Continue to Touch ID** after reviewing the preview. A canceled or unavailable Touch ID prompt stops publication. Each publish command requires its own approval and returns JSON with the post ID and URL when LinkedIn supplies an ID.

The CLI uses LinkedIn’s [self-service sharing endpoint](https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/share-on-linkedin). Its read operation is limited to the signed-in profile.

```sh
go test ./...
```
