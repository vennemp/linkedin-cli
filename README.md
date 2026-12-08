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
./linkedin-cli configure --client-id your-app-client-id
./linkedin-cli login
```

Enter your client secret at the hidden terminal prompt. `configure` saves both values in a local macOS Keychain profile. Run it again to replace them. Set both `LINKEDIN_CLIENT_ID` and `LINKEDIN_CLIENT_SECRET` if you need to override the saved profile for one login.

`login` opens your default browser for LinkedIn sign-in and consent. If the browser fails to open, follow the link shown in the terminal. Use `./linkedin-cli me` to check which profile is connected. Run `login` again when the token expires. `./linkedin-cli logout` removes the local session from Keychain and keeps the app profile available for the next login.

## Preview and publish

```sh
./linkedin-cli post --text 'Hello, LinkedIn!'
./linkedin-cli post --file announcement.txt --visibility public
cat announcement.txt | ./linkedin-cli post --file -
```

Edit the text file before calling `post`. LinkedIn’s [post creation API](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/post-api-schema) accepts `PUBLISHED` on create. A file can hold your draft before publishing.

The default audience is first-degree connections. Choose **Continue to Touch ID** after reviewing the preview. A canceled or unavailable Touch ID prompt stops publication. Each publish command requires its own approval and returns JSON with the post ID and URL when LinkedIn supplies an ID.

The CLI uses LinkedIn’s [self-service sharing endpoint](https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/share-on-linkedin). Its read operation is limited to the signed-in profile.

## Prepare an article with inline images

Create a Markdown file with a top-level heading for the title. Put each image on its own line with blank lines before and after it. Image paths are relative to the Markdown file unless you supply an absolute path.

```markdown
# Deploying the new scanner

The first scan established a baseline.

![Scanner dashboard after the first run](images/dashboard.png)

## What changed

The second scan confirmed the fix.
```

```sh
./linkedin-cli article --file article.md
```

The command opens LinkedIn’s desktop article editor. In the terminal, press Enter to copy each part in order. Paste the title and formatted text into the editor. For each image, open **Media** at that point in the body, use **Command-Shift-G** in the file picker, and paste the copied file path. Place the cursor after the image before pasting the next section. Review the finished draft in LinkedIn and publish there when ready. The editor uses your browser session.

To apply the same workflow to an open draft or article, open its editor in the browser and pass `--existing`.

```sh
go test ./...
```
