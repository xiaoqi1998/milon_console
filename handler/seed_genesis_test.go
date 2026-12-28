package handler

import (
	"strings"
	"testing"
)

func TestSeedGenesisDidOptions(t *testing.T) {
	for _, file := range []string{"seed_actions_steps.go", "vc_issue.go"} {
		if strings.Contains(mustReadFile(t, file), "Suffix:") {
			t.Errorf("%s 仍传入链上分配的 DID 后缀", file)
		}
	}
}

func TestSeedGenesisSftApproval(t *testing.T) {
	src := mustReadFile(t, "seed_actions_steps_sft2.go")
	_, args, ok := strings.Cut(src, `"Approve", provider.Args{`)
	if !ok || !strings.Contains(strings.SplitN(args, "}", 2)[0], `"expires_at_ms"`) {
		t.Fatal("SFT 授权缺少到期时间")
	}
}
