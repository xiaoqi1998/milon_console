package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"milon-api-server/types"
)

const repoVisibilityTTL = 5 * time.Minute

var repoPath = regexp.MustCompile(`^/[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)

func githubRepoName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	path := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	if !repoPath.MatchString(path) || strings.HasSuffix(path, "/.") || strings.HasSuffix(path, "/..") {
		return ""
	}
	return strings.TrimPrefix(path, "/")
}

type repoVisibility struct {
	Public    bool  `json:"public"`
	RefreshMs int64 `json:"refreshMs"`
}

type repoVisibilityCache struct {
	mu      sync.Mutex
	apiBase string
	client  *http.Client
	now     func() time.Time
	name    string
	public  bool
	expires time.Time
}

var footerVisibility = repoVisibilityCache{
	apiBase: "https://api.github.com",
	client: &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	},
	now: time.Now,
}

func (c *repoVisibilityCache) lookup(repo string) repoVisibility {
	name := githubRepoName(repo)
	if name == "" {
		return repoVisibility{RefreshMs: repoVisibilityTTL.Milliseconds()}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if name != c.name || !now.Before(c.expires) {
		c.name = name
		c.public = c.query(name)
		c.expires = now.Add(repoVisibilityTTL)
	}
	return repoVisibility{Public: c.public, RefreshMs: c.expires.Sub(c.now()).Milliseconds()}
}

func (c *repoVisibilityCache) query(name string) bool {
	resp, err := c.client.Get(c.apiBase + "/repos/" + name)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var info struct {
		Private    *bool  `json:"private"`
		Visibility string `json:"visibility"`
		FullName   string `json:"full_name"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return err == nil && json.Unmarshal(body, &info) == nil && info.Private != nil &&
		!*info.Private && info.Visibility == "public" && strings.EqualFold(info.FullName, name)
}

func (h *SystemHandler) RepoVisibility(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, types.SuccessResponse(footerVisibility.lookup(GetBuildInfo().RepoURL), "ok"))
}
