package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const articleEditorURL = "https://www.linkedin.com/article/new/"
const maxArticleBytes = 1024 * 1024

type articleSection struct {
	text      string
	html      string
	imagePath string
	altText   string
}

type articleDraft struct {
	title    string
	sections []articleSection
}

func article(ctx context.Context, args []string, stdin io.Reader, output, stderr io.Writer) error {
	flags := flag.NewFlagSet("article", flag.ContinueOnError)
	flags.SetOutput(stderr)
	filename := flags.String("file", "", "Markdown article with a title and standalone local images")
	existing := flags.Bool("existing", false, "Use an article editor you already opened")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *filename == "" {
		return errors.New("usage: linkedin-cli article --file <draft.md> [--existing]")
	}
	if !nativeSupported {
		return errors.New("the article workflow requires macOS and a build with cgo enabled")
	}

	draft, err := loadArticle(*filename)
	if err != nil {
		return err
	}
	if !*existing {
		if err := openBrowser(ctx, articleEditorURL); err != nil {
			fmt.Fprintln(stderr, "Open LinkedIn's Write article editor:", articleEditorURL)
		}
	}
	return stageArticle(draft, stdin, output, copyArticleClipboard)
}

func loadArticle(filename string) (articleDraft, error) {
	f, err := os.Open(filename)
	if err != nil {
		return articleDraft{}, err
	}
	defer f.Close()
	source, err := io.ReadAll(io.LimitReader(f, maxArticleBytes+1))
	if err != nil {
		return articleDraft{}, fmt.Errorf("read Markdown: %w", err)
	}
	if len(source) > maxArticleBytes || !utf8.Valid(source) || bytes.IndexByte(source, 0) >= 0 {
		return articleDraft{}, errors.New("article must be UTF-8 without NUL bytes and at most 1 MiB")
	}
	dir, err := filepath.Abs(filepath.Dir(filename))
	if err != nil {
		return articleDraft{}, err
	}
	return parseArticle(source, dir)
}

func parseArticle(source []byte, dir string) (articleDraft, error) {
	md := goldmark.New()
	doc := md.Parser().Parse(text.NewReader(source))
	heading, ok := doc.FirstChild().(*ast.Heading)
	if !ok || heading.Level != 1 {
		return articleDraft{}, errors.New("start the Markdown file with a level-one heading for the article title")
	}
	draft := articleDraft{title: strings.TrimSpace(string(heading.Text(source)))}
	if draft.title == "" {
		return articleDraft{}, errors.New("the article title is empty")
	}

	var html, plain bytes.Buffer
	flush := func() {
		if html.Len() > 0 {
			draft.sections = append(draft.sections, articleSection{text: plain.String(), html: html.String()})
			html.Reset()
			plain.Reset()
		}
	}

	for node := heading.NextSibling(); node != nil; node = node.NextSibling() {
		if paragraph, ok := node.(*ast.Paragraph); ok && paragraph.ChildCount() == 1 {
			if image, ok := paragraph.FirstChild().(*ast.Image); ok {
				path, err := articleImagePath(image.Destination, dir)
				if err != nil {
					return articleDraft{}, err
				}
				flush()
				draft.sections = append(draft.sections, articleSection{
					imagePath: path,
					altText:   string(image.Text(source)),
				})
				continue
			}
		}
		if err := ast.Walk(node, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
			if entering && child.Kind() == ast.KindImage {
				return ast.WalkStop, errors.New("place each image in its own Markdown paragraph between sections")
			}
			return ast.WalkContinue, nil
		}); err != nil {
			return articleDraft{}, err
		}
		if err := md.Renderer().Render(&html, source, node); err != nil {
			return articleDraft{}, err
		}
		if plain.Len() > 0 {
			plain.WriteString("\n\n")
		}
		plain.Write(node.Text(source))
	}
	flush()
	if len(draft.sections) == 0 {
		return articleDraft{}, errors.New("add article content below the title")
	}
	return draft, nil
}

func articleImagePath(destination []byte, dir string) (string, error) {
	ref, err := url.Parse(string(destination))
	if err != nil || ref.Scheme != "" || ref.Host != "" || ref.RawQuery != "" || ref.Fragment != "" || ref.Path == "" {
		return "", fmt.Errorf("article image must use a local file path: %q", destination)
	}
	path := filepath.FromSlash(ref.Path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("open article image: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("article image is not a regular file: %s", path)
	}
	return path, nil
}

func stageArticle(draft articleDraft, input io.Reader, output io.Writer, copyToClipboard func(string, string) error) error {
	reader := bufio.NewReader(input)
	next := func(instruction string, text, html string) error {
		if _, err := fmt.Fprintln(output, instruction); err != nil {
			return err
		}
		if _, err := reader.ReadString('\n'); err != nil {
			return fmt.Errorf("waiting for article editor: %w", err)
		}
		return copyToClipboard(text, html)
	}
	if err := next("Press Enter to copy the title, then paste it into the LinkedIn title field.", draft.title, ""); err != nil {
		return err
	}
	for i, section := range draft.sections {
		if section.imagePath != "" {
			if _, err := fmt.Fprintf(output, "Part %d of %d is an image. Put the cursor at the insertion point and open Media.\n", i+1, len(draft.sections)); err != nil {
				return err
			}
			if err := next("Press Enter to copy the image path. In the file picker, use Command-Shift-G and paste the path.", section.imagePath, ""); err != nil {
				return err
			}
			if section.altText != "" {
				if _, err := fmt.Fprintf(output, "Alt text from the draft: %q\n", section.altText); err != nil {
					return err
				}
			}
			continue
		}
		instruction := fmt.Sprintf(
			"Part %d of %d is text. Press Enter to copy it, then paste it into the article body.",
			i+1, len(draft.sections))
		if err := next(instruction, section.text, section.html); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(output, "After inserting the last part, review the draft in LinkedIn.")
	return err
}
