package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRepoVisibilityTransitions(t *testing.T) {
	const repo = "https://github.com/owner/project"
	now := time.Unix(100, 0)
	var calls int
	replies := []struct {
		status int
		body   string
		public bool
	}{
		{404, "", false},
		{200, `{"private":false,"visibility":"public","full_name":"owner/project"}`, true},
		{200, `{"private":true,"visibility":"private","full_name":"owner/project"}`, false},
		{403, "", false},
		{200, `{"visibility":"public"}`, false},
		{200, "invalid", false},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/project" || r.Header.Get("Authorization") != "" {
			t.Errorf("请求地址或凭据错误")
		}
		reply := replies[calls]
		calls++
		w.WriteHeader(reply.status)
		_, _ = w.Write([]byte(reply.body))
	}))
	defer s.Close()
	cache := repoVisibilityCache{apiBase: s.URL, client: s.Client(), now: func() time.Time { return now }}
	for i, reply := range replies {
		if got := cache.lookup(repo); got.Public != reply.public || got.RefreshMs != 300000 {
			t.Fatalf("第 %d 次查询: %+v", i, got)
		}
		now = now.Add(time.Minute)
		if got := cache.lookup(repo); got.Public != reply.public || got.RefreshMs != 240000 || calls != i+1 {
			t.Fatalf("第 %d 次缓存命中: %+v, calls=%d", i, got, calls)
		}
		now = now.Add(4 * time.Minute)
	}
}

func TestRepoVisibilityRejectsUnknownHosts(t *testing.T) {
	for _, repo := range []string{"unknown", "https://github.com.example.org/a/b", "https://github.com/a/b/issues", "https://github.com/a/b?x=1"} {
		if githubRepoName(repo) != "" {
			t.Errorf("非法仓库地址 %q", repo)
		}
	}
}
