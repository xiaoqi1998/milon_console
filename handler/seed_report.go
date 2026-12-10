// handler/seed_report.go
package handler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// ==================== 播种器执行报告 + 链上资产清单 ====================
// 两份产物(用户确认):
//   report.json  每步 status/class/txHash/错误码/耗时/重试次数——失败可定位到单个条目
//   assets.json  链上落地对象清单(账户地址、代币、SFT slot、vesting vid、凭证),**不含私钥**

// 步骤状态。
const (
	seedStepOK       = "ok"       // 链上动作成功
	seedStepSkipped  = "skipped"  // 幂等命中(已存在/冷却/余额充足),目标状态已达成
	seedStepDeferred = "deferred" // 当下做不了(541 cliff 未到 / 513 出资不足),不落幂等键,重跑再试
	seedStepExpected = "expected" // 断言型动作命中预期错误码
	seedStepObserved = "observed" // 断言型动作结果与预期不同——探测到环境行为差异,是观察项不是失败(2026-12-10)
	seedStepFailed   = "failed"   // 单条业务失败,不阻塞后续
	seedStepFatal    = "fatal"    // 根基级故障,中止整轮
)

// 整轮状态。2026-12-10 失败语义重定义(规格书第二节):任务级只有两态——
// failed 仅限根基级故障(节点不可达/派生失败/admin 无 gas/用户中止),
// 其余全部情况(含任意数量的步骤失败/延后/断言不符)都是 completed;
// 原 completed_with_errors 删除,失败明细由 counts/health 如实表达。
const (
	seedRunCompleted = "completed"
	seedRunFailed    = "failed"
)

// SeedStepResult 单条动作 × 单个目标的执行结果。
type SeedStepResult struct {
	Action   string         `json:"action"`
	Label    string         `json:"label,omitempty"`
	Module   string         `json:"module,omitempty"`
	Target   string         `json:"target,omitempty"`
	Status   string         `json:"status"`
	Class    string         `json:"class,omitempty"`
	Code     int            `json:"code,omitempty"`
	TxHash   string         `json:"txHash,omitempty"`
	Error    string         `json:"error,omitempty"`
	Detail   string         `json:"detail,omitempty"`
	Attempts int            `json:"attempts,omitempty"`
	Ms       int64          `json:"ms"`
	At       int64          `json:"at"`
	Data     map[string]any `json:"data,omitempty"` // 产物(地址/vid/tokenId…),资产清单据此汇总
}

// SeedReportCounts 状态计数。
type SeedReportCounts struct {
	Total    int `json:"total"`
	Ok       int `json:"ok"`
	Skipped  int `json:"skipped"`
	Deferred int `json:"deferred"`
	Expected int `json:"expected"`
	Observed int `json:"observed"` // 断言不符的观察项(不是失败)
	Failed   int `json:"failed"`
	Fatal    int `json:"fatal"`
}

// SeedHealth 健康度汇总:替代原 completed_with_errors 的告知作用。
// 「失败仍如实统计但不算任务失败」;Rate = ok/(total-skipped-expected) 百分比。
type SeedHealth struct {
	Total    int `json:"total"`
	Ok       int `json:"ok"`
	Skipped  int `json:"skipped"`
	Deferred int `json:"deferred"`
	Expected int `json:"expected"`
	Observed int `json:"observed"`
	Failed   int `json:"failed"`
	Rate     int `json:"rate"`
}

// SeedReport 整轮执行报告。
type SeedReport struct {
	JobID      string           `json:"jobId,omitempty"`
	ConfigHash string           `json:"configHash,omitempty"`
	Status     string           `json:"status"`
	StartedAt  int64            `json:"startedAt"`
	FinishedAt int64            `json:"finishedAt,omitempty"`
	Fatal      string           `json:"fatal,omitempty"`
	Counts     SeedReportCounts `json:"counts"`
	Health     SeedHealth       `json:"health"`
	Steps      []SeedStepResult `json:"steps"`
}

// seedReportCollector 单 goroutine 收集器(播种任务本身串行执行,无需加锁)。
type seedReportCollector struct {
	rep   SeedReport
	start time.Time
}

func newSeedReportCollector(jobID, configHash string) *seedReportCollector {
	now := time.Now()
	return &seedReportCollector{
		start: now,
		rep: SeedReport{
			JobID: jobID, ConfigHash: configHash, Status: seedRunCompleted,
			StartedAt: now.UnixMilli(), Steps: []SeedStepResult{},
		},
	}
}

func (c *seedReportCollector) add(r SeedStepResult) {
	if r.At == 0 {
		r.At = time.Now().UnixMilli()
	}
	c.rep.Steps = append(c.rep.Steps, r)
	c.recount()
}

func (c *seedReportCollector) recount() {
	var n SeedReportCounts
	n.Total = len(c.rep.Steps)
	for _, s := range c.rep.Steps {
		switch s.Status {
		case seedStepOK:
			n.Ok++
		case seedStepSkipped:
			n.Skipped++
		case seedStepDeferred:
			n.Deferred++
		case seedStepExpected:
			n.Expected++
		case seedStepObserved:
			n.Observed++
		case seedStepFatal:
			n.Fatal++
		default:
			n.Failed++
		}
	}
	c.rep.Counts = n
	// 健康度:ok/(total-skipped-expected),观察项不算失败也不进分母
	h := SeedHealth{
		Total: n.Total, Ok: n.Ok, Skipped: n.Skipped, Deferred: n.Deferred,
		Expected: n.Expected, Observed: n.Observed, Failed: n.Failed,
	}
	if denom := n.Total - n.Skipped - n.Expected; denom > 0 {
		h.Rate = n.Ok * 100 / denom
	}
	c.rep.Health = h
}

// finish 收尾(2026-12-10 失败语义重定义):只有根基级故障 → failed;
// 其余全部情况 → completed。步骤级失败/延后/断言不符都如实留在 counts/health,
// 但不再把整轮标成「有失败」——播种是造数据,个别目标造不出来是可接受的。
func (c *seedReportCollector) finish(fatalMsg string) SeedReport {
	c.recount()
	c.rep.FinishedAt = time.Now().UnixMilli()
	if fatalMsg != "" || c.rep.Counts.Fatal > 0 {
		c.rep.Status = seedRunFailed
		c.rep.Fatal = fatalMsg
		return c.rep
	}
	c.rep.Status = seedRunCompleted
	return c.rep
}

// failures 失败条目摘要(状态回显与日志收尾用)。
func (c *seedReportCollector) failures() []SeedStepResult {
	out := []SeedStepResult{}
	for _, s := range c.rep.Steps {
		if s.Status == seedStepFailed || s.Status == seedStepFatal {
			out = append(out, s)
		}
	}
	return out
}

// ==================== 链上资产清单 ====================

// SeedAssetAccount 账户资产(**永不含私钥**)。
type SeedAssetAccount struct {
	Name      string `json:"name"`
	Role      string `json:"role,omitempty"`
	Address   string `json:"address"`
	Alias     string `json:"alias,omitempty"`
	PublicKey string `json:"publicKey,omitempty"`
}

// SeedAssetToken 代币资产。
type SeedAssetToken struct {
	Symbol     string            `json:"symbol"`
	Name       string            `json:"name,omitempty"`
	Address    string            `json:"address"`
	Decimals   uint8             `json:"decimals"`
	Compliance bool              `json:"compliance,omitempty"`
	Minted     map[string]uint64 `json:"minted,omitempty"`
	Frozen     map[string]uint64 `json:"frozen,omitempty"`
}

// SeedAssetSlot SFT 槽位。
type SeedAssetSlot struct {
	Scenario     string   `json:"scenario"`
	SlotId       uint64   `json:"slotId"`
	TokenIds     []uint64 `json:"tokenIds,omitempty"`
	Transferable bool     `json:"transferable"`
	PostOps      []string `json:"postOps,omitempty"`
}

// SeedAssetSft SFT 集合资产。
type SeedAssetSft struct {
	Key      string          `json:"key"`
	Symbol   string          `json:"symbol,omitempty"`
	Address  string          `json:"address"`
	Royalty  uint16          `json:"royaltyBps,omitempty"`
	Slots    []SeedAssetSlot `json:"slots,omitempty"`
}

// SeedAssetVesting 分配计划资产。
type SeedAssetVesting struct {
	Key        string   `json:"key"`
	Symbol     string   `json:"symbol,omitempty"`
	Token      string   `json:"token,omitempty"`
	Vid        string   `json:"vestingId,omitempty"`
	Recipients int      `json:"recipients"`
	Claimed    []string `json:"claimed,omitempty"`
}

// SeedAssetCred 凭证资产。
type SeedAssetCred struct {
	Issuer       string   `json:"issuer"`
	Schema       string   `json:"schema"`
	CredentialId string   `json:"credentialId,omitempty"`
	Subjects     []string `json:"subjects,omitempty"`
	Lifecycle    []string `json:"lifecycle,omitempty"`
}

// SeedAssetCompliance 合规代币资产。
type SeedAssetCompliance struct {
	Symbol       string `json:"symbol"`
	Address      string `json:"address,omitempty"`
	Mode         string `json:"mode,omitempty"`
	CredentialId string `json:"credentialId,omitempty"`
	Minter       string `json:"minter,omitempty"`
	Receiver     string `json:"receiver,omitempty"`
	Victim       string `json:"victim,omitempty"`
	Rejected     bool   `json:"uncertifiedRejected,omitempty"`
}

// SeedAssetMultisig 多签账户资产。
type SeedAssetMultisig struct {
	Name      string   `json:"name"`
	Address   string   `json:"address"`
	Threshold int      `json:"threshold"`
	Signers   []string `json:"signers,omitempty"`
	HasDid    bool     `json:"hasDid,omitempty"`
}

// SeedAssets 链上资产清单(不含任何私钥)。
type SeedAssets struct {
	ConfigHash string                       `json:"configHash,omitempty"`
	GeneratedAt int64                       `json:"generatedAt"`
	Accounts   map[string]SeedAssetAccount  `json:"accounts"`
	Multisig   []SeedAssetMultisig          `json:"multisig,omitempty"`
	Tokens     []SeedAssetToken             `json:"tokens,omitempty"`
	Sfts       []SeedAssetSft               `json:"sfts,omitempty"`
	Vestings   []SeedAssetVesting           `json:"vestings,omitempty"`
	Creds      []SeedAssetCred              `json:"credentials,omitempty"`
	Compliance []SeedAssetCompliance        `json:"compliance,omitempty"`
	TxCount    int                          `json:"txCount"`
}

// seedBuildAssets 由执行步骤的产物汇总资产清单。
// 只认 ok/skipped/expected 三类步骤——failed 的东西没上链,不进清单。
func seedBuildAssets(configHash string, steps []SeedStepResult) SeedAssets {
	out := SeedAssets{
		ConfigHash: configHash, GeneratedAt: time.Now().UnixMilli(),
		Accounts: map[string]SeedAssetAccount{},
	}
	tokBy := map[string]*SeedAssetToken{}
	sftBy := map[string]*SeedAssetSft{}
	vestBy := map[string]*SeedAssetVesting{}
	credBy := map[string]*SeedAssetCred{}
	cmpBy := map[string]*SeedAssetCompliance{}
	msBy := map[string]*SeedAssetMultisig{}

	str := func(m map[string]any, k string) string {
		s, _ := m[k].(string)
		return s
	}
	u64 := func(m map[string]any, k string) uint64 {
		switch v := m[k].(type) {
		case uint64:
			return v
		case int:
			return uint64(v)
		case int64:
			return uint64(v)
		case float64:
			return uint64(v)
		}
		return 0
	}
	ids := func(m map[string]any, k string) []uint64 {
		raw, _ := m[k].([]any)
		out := make([]uint64, 0, len(raw))
		for _, v := range raw {
			switch n := v.(type) {
			case uint64:
				out = append(out, n)
			case int:
				out = append(out, uint64(n))
			case float64:
				out = append(out, uint64(n))
			}
		}
		return out
	}

	for _, s := range steps {
		if s.Status != seedStepOK && s.Status != seedStepSkipped && s.Status != seedStepExpected {
			continue
		}
		if s.TxHash != "" {
			out.TxCount++
		}
		d := s.Data
		if d == nil {
			d = map[string]any{}
		}
		switch s.Action {
		case "acct.derive":
			out.Accounts[s.Target] = SeedAssetAccount{
				Name: s.Target, Role: str(d, "role"), Address: str(d, "address"),
				Alias: str(d, "alias"), PublicKey: str(d, "publicKey"),
			}
		case "ms.pq_owner":
			m := msBy[s.Target]
			if m == nil {
				m = &SeedAssetMultisig{Name: s.Target}
				msBy[s.Target] = m
			}
			m.Address = str(d, "address")
		case "ms.did":
			if m := msBy[s.Target]; m != nil {
				m.HasDid = true
			}
		case "ms.create":
			m := msBy[s.Target]
			if m == nil {
				m = &SeedAssetMultisig{Name: s.Target}
				msBy[s.Target] = m
			}
			m.Threshold = int(u64(d, "threshold"))
			if raw, ok := d["signers"].([]any); ok {
				for _, v := range raw {
					if s, ok := v.(string); ok {
						m.Signers = append(m.Signers, s)
					}
				}
			}
			if ss, ok := d["signers"].([]string); ok {
				m.Signers = ss
			}
		case "tok.create", "cmp.create_token":
			sym := str(d, "symbol")
			if sym == "" {
				sym = s.Target
			}
			t := tokBy[sym]
			if t == nil {
				t = &SeedAssetToken{Symbol: sym, Minted: map[string]uint64{}, Frozen: map[string]uint64{}}
				tokBy[sym] = t
			}
			if a := str(d, "address"); a != "" {
				t.Address = a
			}
			t.Name = str(d, "name")
			t.Decimals = uint8(u64(d, "decimals"))
			if s.Action == "cmp.create_token" {
				t.Compliance = true
			}
		case "tok.mint", "cmp.mint_to_minter":
			sym := str(d, "symbol")
			t := tokBy[sym]
			if t == nil {
				t = &SeedAssetToken{Symbol: sym, Minted: map[string]uint64{}, Frozen: map[string]uint64{}}
				tokBy[sym] = t
			}
			if t.Minted == nil {
				t.Minted = map[string]uint64{}
			}
			t.Minted[s.Target] = u64(d, "amount")
		case "tok.freeze_demo":
			sym := str(d, "symbol")
			t := tokBy[sym]
			if t == nil {
				t = &SeedAssetToken{Symbol: sym, Minted: map[string]uint64{}, Frozen: map[string]uint64{}}
				tokBy[sym] = t
			}
			if t.Frozen == nil {
				t.Frozen = map[string]uint64{}
			}
			t.Frozen[s.Target] = u64(d, "amount")
		case "sft.create":
			k := str(d, "key")
			if k == "" {
				k = s.Target
			}
			v := sftBy[k]
			if v == nil {
				v = &SeedAssetSft{Key: k}
				sftBy[k] = v
			}
			v.Address = str(d, "address")
			v.Symbol = str(d, "sftSymbol")
			v.Royalty = uint16(u64(d, "royaltyBps"))
		case "sft.slot":
			k := str(d, "key")
			v := sftBy[k]
			if v == nil {
				v = &SeedAssetSft{Key: k}
				sftBy[k] = v
			}
			v.Slots = append(v.Slots, SeedAssetSlot{
				Scenario: str(d, "scenario"), SlotId: u64(d, "slotId"),
				TokenIds: ids(d, "tokenIds"), Transferable: boolOf(d["transferable"]),
			})
		case "sft.post_burn", "sft.post_transfer", "sft.post_reject_transfer", "sft.post_freeze", "sft.post_merge":
			k := str(d, "key")
			if v := sftBy[k]; v != nil && len(v.Slots) > 0 {
				last := &v.Slots[len(v.Slots)-1]
				last.PostOps = append(last.PostOps, s.Action[9:])
			}
		case "vest.create":
			k := str(d, "key")
			v := vestBy[k]
			if v == nil {
				v = &SeedAssetVesting{Key: k}
				vestBy[k] = v
			}
			v.Symbol = str(d, "symbol")
			v.Token = str(d, "token")
			v.Vid = str(d, "vid")
			v.Recipients = int(u64(d, "recipients"))
		case "vest.claim":
			k := str(d, "key")
			v := vestBy[k]
			if v == nil {
				v = &SeedAssetVesting{Key: k}
				vestBy[k] = v
			}
			v.Claimed = append(v.Claimed, s.Target)
		case "vc.issue":
			k := str(d, "issuer") + "|" + str(d, "schema")
			c := credBy[k]
			if c == nil {
				c = &SeedAssetCred{Issuer: str(d, "issuer"), Schema: str(d, "schema")}
				credBy[k] = c
			}
			if id := str(d, "credentialId"); id != "" {
				c.CredentialId = id
			}
			c.Subjects = append(c.Subjects, s.Target)
		case "vc.freeze", "vc.revoke":
			k := str(d, "issuer") + "|" + str(d, "schema")
			c := credBy[k]
			if c == nil {
				c = &SeedAssetCred{Issuer: str(d, "issuer"), Schema: str(d, "schema")}
				credBy[k] = c
			}
			c.Lifecycle = append(c.Lifecycle, fmt.Sprintf("%s:%s", s.Action[3:], s.Target))
		case "cmp.credential_id", "cmp.set_mode", "cmp.add_requirement", "cmp.accept_transfer",
			"cmp.reject_uncertified", "cmp.verify_config":
			sym := str(d, "symbol")
			c := cmpBy[sym]
			if c == nil {
				c = &SeedAssetCompliance{Symbol: sym}
				cmpBy[sym] = c
			}
			switch s.Action {
			case "cmp.credential_id":
				c.CredentialId = str(d, "credentialId")
			case "cmp.set_mode":
				c.Mode = str(d, "mode")
			case "cmp.accept_transfer":
				c.Receiver = s.Target
			case "cmp.reject_uncertified":
				c.Victim = s.Target
				c.Rejected = true
			}
		}
	}

	for _, t := range tokBy {
		if len(t.Minted) == 0 {
			t.Minted = nil
		}
		if len(t.Frozen) == 0 {
			t.Frozen = nil
		}
		out.Tokens = append(out.Tokens, *t)
	}
	for _, v := range sftBy {
		out.Sfts = append(out.Sfts, *v)
	}
	for _, v := range vestBy {
		out.Vestings = append(out.Vestings, *v)
	}
	for _, c := range credBy {
		out.Creds = append(out.Creds, *c)
	}
	for _, c := range cmpBy {
		out.Compliance = append(out.Compliance, *c)
	}
	for _, m := range msBy {
		out.Multisig = append(out.Multisig, *m)
	}
	sortAssets(out.Tokens, out.Sfts, out.Vestings, out.Creds, out.Compliance, out.Multisig)
	return out
}

// sortAssets 资产按稳定键排序,便于两次运行 diff。
func sortAssets(tokens []SeedAssetToken, sfts []SeedAssetSft, vests []SeedAssetVesting,
	creds []SeedAssetCred, cmps []SeedAssetCompliance, mss []SeedAssetMultisig) {
	sort.Slice(tokens, func(i, j int) bool { return tokens[i].Symbol < tokens[j].Symbol })
	sort.Slice(sfts, func(i, j int) bool { return sfts[i].Key < sfts[j].Key })
	sort.Slice(vests, func(i, j int) bool { return vests[i].Key < vests[j].Key })
	sort.Slice(creds, func(i, j int) bool { return creds[i].Issuer+creds[i].Schema < creds[j].Issuer+creds[j].Schema })
	sort.Slice(cmps, func(i, j int) bool { return cmps[i].Symbol < cmps[j].Symbol })
	sort.Slice(mss, func(i, j int) bool { return mss[i].Name < mss[j].Name })
}

func boolOf(v any) bool {
	b, _ := v.(bool)
	return b
}

// seedWriteJSON 原子落盘(tmp + rename),与 SeedState.Save 同款口径。
func seedWriteJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	raw, err := seedMarshalIndent(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
