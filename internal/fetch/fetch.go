package fetch

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const maxBody = 32 << 20

// Client is the shared HTTP client for imports and version checks.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	GitHubTok string
	GitHubAPI string
}

func New() *Client {
	tok := os.Getenv("PUNNET_GITHUB_TOKEN")
	if tok == "" {
		tok = os.Getenv("GITHUB_TOKEN")
	}
	api := os.Getenv("PUNNET_GITHUB_API")
	if api == "" {
		api = "https://api.github.com"
	}
	return &Client{
		HTTP: &http.Client{
			Timeout: 45 * time.Second,
		},
		UserAgent: "punnet",
		GitHubTok: tok,
		GitHubAPI: strings.TrimRight(api, "/"),
	}
}

func (c *Client) Get(url string) ([]byte, http.Header, error) {
	body, header, _, err := c.GetFinal(url)
	return body, header, err
}

// GetFinal is Get plus the URL after redirects.
func (c *Client) GetFinal(url string) ([]byte, http.Header, string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, "", err
	}
	c.decorate(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, "", fmt.Errorf("%s: HTTP %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, nil, "", err
	}
	if len(body) > maxBody {
		return nil, nil, "", fmt.Errorf("%s: response larger than %d bytes", url, maxBody)
	}
	final := url
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return body, resp.Header, final, nil
}

func (c *Client) Head(url string) (http.Header, string, error) {
	req, err := http.NewRequest(http.MethodHead, url, nil)
	if err != nil {
		return nil, "", err
	}
	c.decorate(req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("%s: HTTP %s", url, resp.Status)
	}
	final := url
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return resp.Header, final, nil
}

func (c *Client) decorate(req *http.Request) {
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "*/*")
	if c.GitHubTok != "" && isGitHub(req.URL.Host) {
		req.Header.Set("Authorization", "Bearer "+c.GitHubTok)
		req.Header.Set("Accept", "application/vnd.github+json")
	}
}

func isGitHub(host string) bool {
	host = strings.ToLower(host)
	return host == "api.github.com" || host == "github.com" || strings.HasSuffix(host, ".github.com")
}
