package handler

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"milon-api-server/types"

	"github.com/btcsuite/btcutil/base58"
	milon "github.com/milon-labs/milon-go-sdk"
	"github.com/milon-labs/milon-go-sdk/api"
	"github.com/milon-labs/milon-go-sdk/lib"
	"github.com/milon-labs/milon-go-sdk/provider"
)

// ==================== 体检中心:L2 三方对账(链上 vs scan 索引) ====================
// 对账原则:
//   - 链上读数是事实基准(经 MC 直连 RPC/view);scan 索引是待验证对象;
//   - 首次不一致不算「脏」:等 200ms 重读一次(scan 带 _t 防缓存 + 链上重查),
//     重读一致 → warn/lag(索引滞后);仍不一致 → fail/dirty(真实差异);
//   - 精度可解释差异(decimals 单位/float64 丢精度/截断)→ warn/precision;
//   - 索引缺失/为空 → warn/missing;scan 或链上取数失败 → fail/api_error;
//   - 链上无 O(1) 对照来源的字段在 checkup_matrix.go 里声明为 blind,
//     每轮以 Category=blind 的条目集中呈现,不伪造对账结论。

const (
	checkupMaxAccountTargets       = 8
	checkupMaxTokenTargets         = 10
	checkupMaxSFTTargets           = 10
	checkupMaxBlockTargets         = 4
	checkupMaxTxTargets            = 6
	checkupTokenHolderSampleLimit  = 10
	checkupSFTTokenSampleLimit     = 5
	checkupReconcileEvidenceKeyLen = 600
)

// checkupReconcileRetryDelay 首次不一致到重读确认的等待(var:测试可缩到 1ms)。
var checkupReconcileRetryDelay = 200 * time.Millisecond

// errCheckupIndexFieldAbsent 索引接口根本没暴露该字段(区别于字段值为空)。
var errCheckupIndexFieldAbsent = errors.New("索引未暴露该字段")

// errCheckupNotReady 链端聚合/索引尚未就绪(如 SFT 1297/1298),该字段跳过而非报错。
var errCheckupNotReady = errors.New("链端聚合尚未就绪")

// errCheckupScanUpstream 上游 scan 索引服务自身异常(传输失败 / HTTP 5xx / scan 返回非 0 错误码)。
// 这类失败与「本服务或链端取数失败」性质不同:索引服务挂了不代表数据脏,
// 统一归 CheckupCatUpstream 单独统计,不混进 dirty。
var errCheckupScanUpstream = errors.New("上游 scan 索引异常")

// checkupChainBlock 链上区块头摘要。
type checkupChainBlock struct {
	Height      uint64
	Hash        string
	PrevHash    string
	TxCount     uint32
	TimestampMs int64
}

// checkupChainTx 链上交易回执摘要。
type checkupChainTx struct {
	Found      bool
	Hash       string
	Payer      string
	State      string // success | failed | pending
	StampMs    int64
	GasCharged uint64
}

// checkupChainReader 链上只读数据源抽象。真实实现包 milon.Client;单测注入 fake。
type checkupChainReader interface {
	MILBalance(addr string) (uint64, error)
	CallView(app, method string, args map[string]any) (any, error)
	Block(height uint64) (checkupChainBlock, error)
	Tx(hash string) (checkupChainTx, error)
}

// checkupHeadHeightReader 可选能力:读链头高度(挑选区块对账目标用)。
type checkupHeadHeightReader interface {
	HeadHeight() (uint64, error)
}

// checkupMilonReader checkupChainReader 的真实实现。
type checkupMilonReader struct{ mc *milon.Client }

func (r *checkupMilonReader) MILBalance(addr string) (uint64, error) {
	a, err := types.ParseAddress(addr)
	if err != nil {
		return 0, err
	}
	return r.mc.BalanceOf(&a)
}

func (r *checkupMilonReader) CallView(app, method string, args map[string]any) (any, error) {
	return flowCallView(r.mc, app, method, provider.Args(args))
}

func (r *checkupMilonReader) HeadHeight() (uint64, error) {
	_, h, _, _, err := chainHeadInfo(r.mc)
	return h, err
}

func (r *checkupMilonReader) Block(height uint64) (checkupChainBlock, error) {
	res, err := r.mc.GetBlockByHeight(height, milon.WithRequestID(lib.RequestID(time.Now().UnixMilli())))
	if err != nil {
		return checkupChainBlock{}, err
	}
	if res == nil || res.BodyBlock == nil {
		return checkupChainBlock{}, fmt.Errorf("区块 %d 无数据", height)
	}
	b := res.BodyBlock
	return checkupChainBlock{
		Height:      b.Number,
		Hash:        hexEncode32(b.Hash),
		PrevHash:    hexEncode32(b.PrevHash),
		TxCount:     b.TxCount,
		TimestampMs: checkupStampMs(int64(b.Timestamp)),
	}, nil
}

func (r *checkupMilonReader) Tx(hash string) (checkupChainTx, error) {
	res, err := r.mc.GetTxByHash(hash, milon.WithRequestID(lib.RequestID(time.Now().UnixMilli())))
	if err != nil {
		return checkupChainTx{}, err
	}
	if res == nil || res.BodyTxHistory == nil {
		return checkupChainTx{Found: false, Hash: hash}, nil
	}
	th := res.BodyTxHistory
	tx := checkupChainTx{
		Found:      true,
		Hash:       hash,
		StampMs:    checkupStampMs(int64(th.Stamp)),
		GasCharged: th.Receipt.GasCharged,
	}
	switch th.Receipt.State {
	case api.TxStateSuccess:
		tx.State = "success"
	case api.TxStateFailed, api.TxStatePreFail:
		tx.State = "failed"
	default:
		tx.State = "pending"
	}
	if th.Payer != nil && int(*th.Payer) < len(th.Signatures) {
		tx.Payer = th.Signatures[*th.Payer].Signer.ToBase58()
	} else if len(th.Signatures) > 0 {
		tx.Payer = th.Signatures[0].Signer.ToBase58()
	}
	return tx, nil
}

// chainReader 懒建链上读数器(测试在 cc.reader 注入 fake)。
func (cc *checkupCtx) chainReader() checkupChainReader {
	if cc == nil {
		return nil
	}
	if cc.reader != nil {
		return cc.reader
	}
	if cc.MC != nil {
		return &checkupMilonReader{mc: cc.MC}
	}
	return nil
}

func checkupSleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	if ctx == nil {
		<-t.C
		return
	}
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

// ---------- 标量规范化 / 分类器 ----------

func checkupScalarText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case bool:
		if x {
			return "true"
		}
		return "false"
	case uint64:
		return strconv.FormatUint(x, 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case float64:
		if x == float64(int64(x)) && x < 1e15 && x > -1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// checkupNormNumber 把十进制整数/小数/科学计数字符串规约为 *big.Int(非整数返回 false)。
func checkupNormNumber(s string) (*big.Int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	if i, ok := new(big.Int).SetString(s, 10); ok {
		return i, true
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || !r.IsInt() {
		return nil, false
	}
	return new(big.Int).Set(r.Num()), true
}

func checkupValuesEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ta, tb := checkupScalarText(a), checkupScalarText(b)
	if ta == tb {
		return true
	}
	if ta == "" || tb == "" {
		return false
	}
	na, oka := checkupNormNumber(ta)
	nb, okb := checkupNormNumber(tb)
	if oka && okb {
		return na.Cmp(nb) == 0
	}
	return false
}

func checkupBrief(s string) string {
	r := []rune(s)
	if len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return s
}

// checkupPrecisionExplain 判断两个数值差异是否能用精度/单位解释。
func checkupPrecisionExplain(a, b string) (string, bool) {
	ia, oka := checkupNormNumber(a)
	ib, okb := checkupNormNumber(b)
	if !oka || !okb {
		return "", false
	}
	pow := big.NewInt(1)
	ten := big.NewInt(10)
	for k := 1; k <= 18; k++ {
		pow.Mul(pow, ten)
		if new(big.Int).Mul(new(big.Int).Set(ib), pow).Cmp(ia) == 0 {
			return fmt.Sprintf("十进制单位差异:链上 = 索引 × 10^%d(decimals 未换算)", k), true
		}
		if new(big.Int).Mul(new(big.Int).Set(ia), pow).Cmp(ib) == 0 {
			return fmt.Sprintf("十进制单位差异:索引 = 链上 × 10^%d", k), true
		}
	}
	// 大整数被 float64 舍入(如 2^53+1 → 2^53)
	if fa, _, err := big.ParseFloat(a, 10, 64, big.ToNearestEven); err == nil {
		f, _ := fa.Float64()
		if fb := new(big.Float).SetFloat64(f); fb != nil {
			if bi, _ := fb.Int(nil); bi != nil && bi.Cmp(ib) == 0 {
				return "索引值等于链上值的 float64 舍入(大整数精度丢失)", true
			}
		}
	}
	// 字符串截断(索引是链上十进制文本的短前缀)
	if len(b) >= 6 && len(b) < len(a) && strings.HasPrefix(a, b) {
		return "索引值疑似被截断(链上前缀匹配)", true
	}
	return "", false
}

// classifyCheckupDiff 差异分类器(纯函数)。
// 顺序:Equal→pass;nil/空→warn/missing;精度可解释→warn/precision;否则→fail/dirty。
// 重读确认后的 lag 由 reconcileL2Field 负责改写。
func classifyCheckupDiff(onchain, index, local any) (status, category, conclusion string) {
	oc := checkupScalarText(onchain)
	idx := checkupScalarText(index)
	if checkupValuesEqual(onchain, index) {
		return CheckupStatusPass, "", "一致"
	}
	if index == nil || strings.TrimSpace(idx) == "" {
		return CheckupStatusWarn, CheckupCatMissing, "索引侧缺失或为空(链上=" + checkupBrief(oc) + ")"
	}
	if onchain == nil || strings.TrimSpace(oc) == "" {
		return CheckupStatusWarn, CheckupCatMissing, "链上读数缺失或为空(索引=" + checkupBrief(idx) + ")"
	}
	if reason, ok := checkupPrecisionExplain(oc, idx); ok {
		return CheckupStatusWarn, CheckupCatPrecision, reason
	}
	return CheckupStatusFail, CheckupCatDirty, fmt.Sprintf("不一致: 链上=%s 索引=%s", checkupBrief(oc), checkupBrief(idx))
}

// checkupEvidenceVal 把任意读数转成适合 JSON evidence 的值(大整数转字符串防 JS 丢精度)。
func checkupEvidenceVal(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string, bool:
		return x
	case uint64:
		return strconv.FormatUint(x, 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	case float64:
		if x == float64(int64(x)) && x < 1e15 && x > -1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return x
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		if len(raw) > checkupReconcileEvidenceKeyLen {
			return string(raw[:checkupReconcileEvidenceKeyLen]) + "…"
		}
		var out any
		if json.Unmarshal(raw, &out) == nil {
			return out
		}
		return string(raw)
	}
}

// ---------- item 构造 ----------

func checkupL2Item(object string, target checkupTarget, field string) CheckupItem {
	idTarget := target.Address
	if idTarget == "" {
		idTarget = target.Label
	}
	if idTarget == "" {
		idTarget = "unknown"
	}
	return CheckupItem{
		ID:     "L2." + object + "." + idTarget + "." + field,
		Layer:  "L2",
		Group:  object,
		Title:  object + "." + field,
		Target: map[string]any{"kind": target.Kind, "address": target.Address, "label": target.Label},
	}
}

func checkupL2SkipItem(object string, t checkupTarget, field, category, conclusion string, extra map[string]any) CheckupItem {
	it := checkupL2Item(object, t, field)
	it.Status = CheckupStatusSkip
	it.Category = category
	it.Conclusion = conclusion
	ev := map[string]any{"object": object, "field": field, "address": t.Address, "checkedAt": checkupNow()}
	for k, v := range extra {
		ev[k] = v
	}
	it.Evidence = ev
	return it
}

// checkupApplyClassification 把分类结果写进 item(status/category/conclusion/evidence)。
func checkupApplyClassification(it *CheckupItem, onchain, index, local any) {
	st, cat, concl := classifyCheckupDiff(onchain, index, local)
	it.Status, it.Category, it.Conclusion = st, cat, concl
	if it.Evidence == nil {
		it.Evidence = map[string]any{}
	}
	it.Evidence["onchain"] = checkupEvidenceVal(onchain)
	it.Evidence["index"] = checkupEvidenceVal(index)
	if local != nil {
		it.Evidence["local"] = checkupEvidenceVal(local)
	}
}

// compareCheckupField 比较一个标量字段并返回 L2 item(纯比较,不重试)。
func compareCheckupField(cc *checkupCtx, object, target, field string, onchain, index, local any) CheckupItem {
	it := CheckupItem{
		ID:       "L2." + object + "." + target + "." + field,
		Layer:    "L2",
		Group:    object,
		Title:    object + "." + field,
		Target:   map[string]any{"address": target},
		Evidence: map[string]any{"object": object, "field": field, "address": target, "checkedAt": checkupNow()},
	}
	if cc != nil && cc.RunID != "" {
		it.Evidence["runId"] = cc.RunID
	}
	checkupApplyClassification(&it, onchain, index, local)
	return it
}

type checkupReconcileFetch func() (onchain any, index any, err error)

// reconcileL2Field 取一对读数并分类;dirty 时等 200ms 重读一次确认(lag / dirty)。
func reconcileL2Field(cc *checkupCtx, object string, target checkupTarget, field string, fetch checkupReconcileFetch) CheckupItem {
	it := checkupL2Item(object, target, field)
	it.Evidence = map[string]any{
		"object": object, "field": field, "address": target.Address, "checkedAt": checkupNow(),
	}
	if cc != nil && cc.RunID != "" {
		it.Evidence["runId"] = cc.RunID
	}
	onchain, index, err := fetch()
	if err != nil {
		if errors.Is(err, errCheckupIndexFieldAbsent) {
			it.Status = CheckupStatusSkip
			it.Conclusion = "索引侧未暴露该字段,无法对账(盲区候选)"
			it.Evidence["reason"] = err.Error()
			return it
		}
		if errors.Is(err, errCheckupNotReady) {
			it.Status = CheckupStatusSkip
			it.Conclusion = "链端聚合尚未就绪,跳过对账: " + err.Error()
			it.Evidence["reason"] = err.Error()
			return it
		}
		if errors.Is(err, errCheckupScanUpstream) {
			// 上游 scan 索引服务异常:不算脏数据,单独归类(仍记 fail,便于暴露索引不可用)
			it.Status = CheckupStatusFail
			it.Category = CheckupCatUpstream
			it.Conclusion = "上游索引异常(非脏数据): " + truncateErr(err)
			it.Evidence["error"] = err.Error()
			it.Evidence["upstream"] = true
			return it
		}
		it.Status = CheckupStatusFail
		it.Category = CheckupCatAPIError
		it.Conclusion = "取数失败: " + truncateErr(err)
		it.Evidence["error"] = err.Error()
		return it
	}
	checkupApplyClassification(&it, onchain, index, nil)
	if it.Status != CheckupStatusFail || it.Category != CheckupCatDirty {
		return it
	}
	ctx := context.Background()
	if cc != nil && cc.Ctx != nil {
		ctx = cc.Ctx
	}
	checkupSleep(ctx, checkupReconcileRetryDelay)
	oc2, idx2, err2 := fetch()
	if err2 != nil {
		it.Evidence["retry"] = map[string]any{"error": err2.Error()}
		return it
	}
	st2, cat2, _ := classifyCheckupDiff(oc2, idx2, nil)
	it.Evidence["retry"] = map[string]any{
		"status": st2, "category": cat2,
		"onchain": checkupEvidenceVal(oc2), "index": checkupEvidenceVal(idx2),
	}
	if st2 == CheckupStatusPass {
		it.Status = CheckupStatusWarn
		it.Category = CheckupCatLag
		it.Conclusion = "首次不一致,200ms 后重读一致(索引滞后)"
		it.Evidence["onchain"] = checkupEvidenceVal(oc2)
		it.Evidence["index"] = checkupEvidenceVal(idx2)
		it.Evidence["retried"] = true
		return it
	}
	it.Evidence["retried"] = true
	return it
}

// ---------- 目标解析(播种数据集优先 → scan 自举 → 空) ----------

// checkupSnapshotCreatedMs 账号本快照文件的落盘时刻(毫秒);取不到返回 0(未知,不过滤)。
func checkupSnapshotCreatedMs(datasetID string) int64 {
	p := accountSnapshotPath(seedAccountBookDir, datasetID)
	if p == "" {
		return 0
	}
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.ModTime().UnixMilli()
}

// checkupSeedDatasetAccounts 取播种数据集账号本里「属于当前链」的账户。
//
// notBeforeMs > 0(当前链创世时间)时丢弃创建时刻早于它的快照:链重置后旧账号本里的
// 地址在当前链上根本不存在,拿它们当对账目标只会得到一堆「账户不存在」取数失败
// (2026-12-21 体检 8 个账户 balance 全挂即此因)。传 0 = 不过滤(无链上下文/测试)。
func checkupSeedDatasetAccounts(notBeforeMs int64) []checkupTarget {
	type ds struct {
		id      string
		created int64
	}
	fresh := func(created int64) bool {
		return notBeforeMs <= 0 || created <= 0 || created >= notBeforeMs
	}
	reg := loadSeedDatasetRegistry(seedDatasetRegistryPath)
	list := make([]ds, 0, len(reg))
	for id, meta := range reg {
		list = append(list, ds{id: id, created: meta.CreatedAt})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].created != list[j].created {
			return list[i].created > list[j].created
		}
		return list[i].id < list[j].id
	})
	seen := map[string]bool{}
	out := []checkupTarget{}
	appendRows := func(rows []AccountBookEntry) {
		for _, r := range rows {
			if r.Address == "" || seen[r.Address] {
				continue
			}
			seen[r.Address] = true
			out = append(out, checkupTarget{Kind: "account", Address: r.Address, Label: r.Name})
			if len(out) >= checkupMaxAccountTargets {
				return
			}
		}
	}
	for _, d := range list {
		if !fresh(d.created) {
			continue // 旧链残留快照:当前链上没有这些账户
		}
		appendRows(loadAccountSnapshot(seedAccountBookDir, d.id))
		if len(out) >= checkupMaxAccountTargets {
			break
		}
	}
	if len(out) == 0 && len(list) == 0 {
		// 登记表为空时才按文件名回落扫快照(用文件落盘时刻判断是否属于当前链)。
		// 登记表非空但全被过滤 = 这些数据集明确属于旧链,不能再从磁盘上把它们捞回来。
		ids := listAccountSnapshotIDs(seedAccountBookDir)
		for i := len(ids) - 1; i >= 0 && len(out) < checkupMaxAccountTargets; i-- {
			if !fresh(checkupSnapshotCreatedMs(ids[i])) {
				continue
			}
			appendRows(loadAccountSnapshot(seedAccountBookDir, ids[i]))
		}
	}
	return out
}

// checkupResolveGenesisTimeMs 当前链创世时间(毫秒,取自 block 0);取不到返回 0。
func checkupResolveGenesisTimeMs(cc *checkupCtx) int64 {
	if cc == nil {
		return 0
	}
	if r := cc.chainReader(); r != nil {
		if b, err := r.Block(0); err == nil && b.TimestampMs > 0 {
			return b.TimestampMs
		}
	}
	if cc.MC != nil {
		if _, _, _, gTime, err := chainHeadInfo(cc.MC); err == nil && gTime > 0 {
			return gTime
		}
	}
	return 0
}

func checkupResolveHeadHeight(cc *checkupCtx) uint64 {
	if cc == nil {
		return 0
	}
	if r := cc.chainReader(); r != nil {
		if hr, ok := r.(checkupHeadHeightReader); ok {
			if h, err := hr.HeadHeight(); err == nil {
				return h
			}
		}
	}
	return 0
}

// checkupBlockCandidates 区块对账候选高度:链头往前 3 个 + 1 个历史(head/2),
// 再追加链头附近若干备选(索引通常落后链头几个块,head~head-2 常取不到)。
func checkupBlockCandidates(head uint64) []uint64 {
	cands := []uint64{head}
	if head >= 1 {
		cands = append(cands, head-1)
	}
	if head >= 2 {
		cands = append(cands, head-2)
	}
	if head/2 > 0 {
		cands = append(cands, head/2)
	}
	for d := uint64(3); d <= 8; d++ {
		if head < d {
			break
		}
		cands = append(cands, head-d)
	}
	seen := map[uint64]bool{}
	out := []uint64{}
	for _, h := range cands {
		if h == 0 || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

// checkupScanBlockAvailable 索引是否已收录该高度区块。链头附近区块索引可能还没落库,
// 直接拿它们对账只会得到一堆上游错误(2026-12-21 体检 head~head-2 全是 scan 8013)。
func checkupScanBlockAvailable(cc *checkupCtx, h uint64) bool {
	raw, resp := checkupScanGet(cc, "/index/block/"+strconv.FormatUint(h, 10), nil)
	if err := checkupScanRespError(resp); err != nil {
		return false
	}
	return checkupDecodeObject(raw) != nil
}

// buildCheckupTargets 组装对账目标:账户取播种数据集账号本(优先),其余从 scan 自举。
func buildCheckupTargets(cc *checkupCtx) checkupTargets {
	tg := checkupTargets{}
	if cc == nil {
		return tg
	}
	ctx := context.Background()
	if cc.Ctx != nil {
		ctx = cc.Ctx
	}
	base := checkupScanBase()

	tg.Accounts = checkupSeedDatasetAccounts(checkupResolveGenesisTimeMs(cc))
	if len(tg.Accounts) == 0 {
		if r := checkupScanRequest(ctx, base, "GET", "/index/mil_holder_list", checkupListParams(), nil); checkupScanRespError(&r) == nil {
			if d := checkupDecodeObject(r.Raw); d != nil {
				list, _ := d["list"].([]any)
				seen := map[string]bool{}
				for _, x := range list {
					m, _ := x.(map[string]any)
					if m == nil {
						continue
					}
					addr := checkupScalarText(m["account"])
					if addr == "" {
						addr = checkupScalarText(m["address"])
					}
					if addr == "" || seen[addr] {
						continue
					}
					seen[addr] = true
					tg.Accounts = append(tg.Accounts, checkupTarget{Kind: "account", Address: addr})
					if len(tg.Accounts) >= checkupMaxAccountTargets {
						break
					}
				}
			}
		}
	}

	if r := checkupScanRequest(ctx, base, "GET", "/index/token_list", checkupListParams(), nil); checkupScanRespError(&r) == nil {
		if d := checkupDecodeObject(r.Raw); d != nil {
			list, _ := d["list"].([]any)
			seen := map[string]bool{}
			for _, x := range list {
				m, _ := x.(map[string]any)
				if m == nil {
					continue
				}
				addr := checkupScalarText(m["token"])
				if addr == "" || seen[addr] {
					continue
				}
				seen[addr] = true
				label := ""
				if meta, _ := m["rpc_token_metadata"].(map[string]any); meta != nil {
					label = checkupScalarText(meta["symbol"])
					if label == "" {
						label = checkupScalarText(meta["name"])
					}
				}
				tg.Tokens = append(tg.Tokens, checkupTarget{Kind: "token", Address: addr, Label: label})
				if len(tg.Tokens) >= checkupMaxTokenTargets {
					break
				}
			}
		}
	}

	if r := checkupScanRequest(ctx, base, "GET", "/index/sft_list", checkupListParams(), nil); checkupScanRespError(&r) == nil {
		if d := checkupDecodeObject(r.Raw); d != nil {
			list, _ := d["list"].([]any)
			seen := map[string]bool{}
			for _, x := range list {
				m, _ := x.(map[string]any)
				if m == nil {
					continue
				}
				addr := checkupScalarText(m["sft"])
				if addr == "" || seen[addr] {
					continue
				}
				seen[addr] = true
				label := ""
				if meta, _ := m["rpc_sft_metadata"].(map[string]any); meta != nil {
					label = checkupScalarText(meta["symbol"])
					if label == "" {
						label = checkupScalarText(meta["name"])
					}
				}
				tg.SFTs = append(tg.SFTs, checkupTarget{Kind: "sft", Address: addr, Label: label})
				if len(tg.SFTs) >= checkupMaxSFTTargets {
					break
				}
			}
		}
	}

	// 区块:链头往前 3 个 + 1 个历史(head/2),并只保留索引已收录的高度
	if head := checkupResolveHeadHeight(cc); head > 0 {
		cands := checkupBlockCandidates(head)
		for _, h := range cands {
			if len(tg.Blocks) >= checkupMaxBlockTargets {
				break
			}
			if checkupScanBlockAvailable(cc, h) {
				tg.Blocks = append(tg.Blocks, h)
			}
		}
		if len(tg.Blocks) == 0 {
			// 索引整体不可用:保留原候选,让上游错误显式暴露成 upstream 条目,
			// 而不是静默跳过区块对账。
			for _, h := range cands {
				if len(tg.Blocks) >= checkupMaxBlockTargets {
					break
				}
				tg.Blocks = append(tg.Blocks, h)
			}
		}
	}

	// 交易:scan 全局 tx_list 前若干个(tx_list 抖动/为空时无交易样本 → 后续 skip)
	if r := checkupScanRequest(ctx, base, "GET", "/index/tx_list", checkupListParams(), nil); checkupScanRespError(&r) == nil {
		if d := checkupDecodeObject(r.Raw); d != nil {
			list, _ := d["list"].([]any)
			seen := map[string]bool{}
			for _, x := range list {
				m, _ := x.(map[string]any)
				if m == nil {
					continue
				}
				hash := checkupScalarText(m["tx_hash"])
				if hash == "" || seen[hash] {
					continue
				}
				seen[hash] = true
				label := checkupScalarText(m["block_height"])
				tg.Txs = append(tg.Txs, checkupTarget{Kind: "tx", Address: hash, Label: label})
				if len(tg.Txs) >= checkupMaxTxTargets {
					break
				}
			}
		}
	}
	return tg
}

// resolveCheckupTargets 解析并缓存本次体检的目标集合(不 panic;失败给空集合)。
func resolveCheckupTargets(cc *checkupCtx) checkupTargets {
	if cc == nil {
		return checkupTargets{}
	}
	cc.targetsOnce.Do(func() {
		cc.targets = buildCheckupTargets(cc)
	})
	return cc.targets
}

// ---------- JSON 读值辅助 ----------

// checkupDecodeObject 把 scan data 解成 map(保留大整数原文为 json.Number)。
func checkupDecodeObject(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil
	}
	return m
}

func checkupMapGetFold(m map[string]any, keys ...string) any {
	if m == nil {
		return nil
	}
	for _, want := range keys {
		if v, ok := m[want]; ok {
			return v
		}
	}
	for _, want := range keys {
		for k, v := range m {
			if strings.EqualFold(k, want) {
				return v
			}
		}
	}
	return nil
}

func checkupFirstPresent(m map[string]any, keys ...string) (any, bool) {
	if m == nil {
		return nil, false
	}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	return nil, false
}

func checkupAnyU64(v any) (uint64, error) {
	if v == nil {
		return 0, fmt.Errorf("空值")
	}
	switch x := v.(type) {
	case json.Number:
		if u, err := strconv.ParseUint(x.String(), 10, 64); err == nil {
			return u, nil
		}
		if f, err := x.Float64(); err == nil && f >= 0 {
			return uint64(f), nil
		}
		return 0, fmt.Errorf("非法数字 %s", x.String())
	case string:
		s := strings.TrimSpace(x)
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return u, nil
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 {
			return uint64(f), nil
		}
		return 0, fmt.Errorf("非法数字字符串 %q", x)
	default:
		return toUint64(v)
	}
}

// checkupStampMs 时间戳统一成毫秒(与前端 explorerStampMs 同口径:<1e11 视为秒)。
func checkupStampMs(v any) int64 {
	n, err := checkupAnyU64(v)
	if err != nil {
		return 0
	}
	if n < 100_000_000_000 {
		return int64(n) * 1000
	}
	return int64(n)
}

// checkupViewFailureMsg 把 view 失败载荷转成可读文本(带 Code)。
func checkupViewFailureMsg(v any) string {
	if f, ok := v.(*api.ApiFailure); ok {
		code := 0
		if f.Code != nil {
			code = int(*f.Code)
		}
		return fmt.Sprintf("%s (Code=%d)", f.Message, code)
	}
	return fmt.Sprintf("%v", v)
}

// checkupViewU64 把 view 返回值转 u64;链端 512(账户无记录)视为 0。
func checkupViewU64(v any) (uint64, error) {
	if f, ok := v.(*api.ApiFailure); ok {
		if f.Code != nil && *f.Code == 512 {
			return 0, nil
		}
		return 0, fmt.Errorf("链端错误: %s", checkupViewFailureMsg(f))
	}
	if m, ok := v.(map[string]any); ok {
		if c := checkupMapGetFold(m, "Code"); c != nil {
			code, _ := checkupAnyU64(c)
			if code == 512 {
				return 0, nil
			}
			return 0, fmt.Errorf("链端错误: Code=%v Message=%v", c, checkupMapGetFold(m, "Message"))
		}
		if msg := checkupMapGetFold(m, "Message"); msg != nil {
			return 0, fmt.Errorf("链端错误: %v", msg)
		}
	}
	return checkupAnyU64(v)
}

// ---------- scan 取数辅助 ----------

func checkupScanGet(cc *checkupCtx, path string, params url.Values) (json.RawMessage, *checkupScanResp) {
	ctx := context.Background()
	if cc != nil && cc.Ctx != nil {
		ctx = cc.Ctx
	}
	r := checkupScanRequest(ctx, checkupScanBase(), "GET", path, params, nil)
	return r.Raw, &r
}

func checkupScanRespError(resp *checkupScanResp) error {
	if resp == nil {
		return fmt.Errorf("scan 请求失败")
	}
	if resp.Transport != "" {
		return fmt.Errorf("%w: %s", errCheckupScanUpstream, resp.Transport)
	}
	if resp.HTTPStatus < 200 || resp.HTTPStatus >= 300 {
		err := fmt.Errorf("scan HTTP %d: %s", resp.HTTPStatus, checkupSnippet([]byte(resp.ErrMsg)))
		if resp.HTTPStatus >= 500 {
			return fmt.Errorf("%w: %s", errCheckupScanUpstream, err.Error())
		}
		return err
	}
	if resp.Code != 0 {
		// scan 自身返回业务错误码(如 8013 server error):索引服务没能提供数据,
		// 属上游异常,不是链上/索引数据不一致。
		return fmt.Errorf("%w: scan code=%d: %s", errCheckupScanUpstream, resp.Code, checkupSnippet([]byte(resp.ErrMsg)))
	}
	return nil
}

func fetchCheckupScanAccount(cc *checkupCtx, addr string) (map[string]any, error) {
	raw, resp := checkupScanGet(cc, "/index/account/"+url.PathEscape(addr), nil)
	if err := checkupScanRespError(resp); err != nil {
		return nil, err
	}
	m := checkupDecodeObject(raw)
	if m == nil {
		return nil, nil
	}
	mi, _ := m["mil_info"].(map[string]any)
	return mi, nil
}

func fetchCheckupTokenIndexItem(cc *checkupCtx, token string) (map[string]any, error) {
	q := url.Values{"token": {token}, "page": {"1"}, "page_size": {"10"}}
	raw, resp := checkupScanGet(cc, "/index/token_list", q)
	if err := checkupScanRespError(resp); err != nil {
		return nil, err
	}
	d := checkupDecodeObject(raw)
	if d == nil {
		return nil, nil
	}
	list, _ := d["list"].([]any)
	if len(list) == 0 {
		return nil, nil
	}
	it, _ := list[0].(map[string]any)
	return it, nil
}

func fetchCheckupTokenHolderList(cc *checkupCtx, token string) ([]map[string]any, error) {
	raw, resp := checkupScanGet(cc, "/index/token/"+url.PathEscape(token)+"/holder_list", checkupListParams())
	if err := checkupScanRespError(resp); err != nil {
		return nil, err
	}
	d := checkupDecodeObject(raw)
	if d == nil {
		return nil, nil
	}
	arr, _ := d["list"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func fetchCheckupBlockPair(cc *checkupCtx, r checkupChainReader, h uint64) (checkupChainBlock, map[string]any, error) {
	if r == nil {
		return checkupChainBlock{}, nil, fmt.Errorf("链上客户端不可用")
	}
	b, err := r.Block(h)
	if err != nil {
		return checkupChainBlock{}, nil, fmt.Errorf("链上区块 %d: %w", h, err)
	}
	raw, resp := checkupScanGet(cc, "/index/block/"+strconv.FormatUint(h, 10), nil)
	if err := checkupScanRespError(resp); err != nil {
		return checkupChainBlock{}, nil, err
	}
	return b, checkupDecodeObject(raw), nil
}

func fetchCheckupTxIndexItem(cc *checkupCtx, hash, blockHint string) (map[string]any, error) {
	q := url.Values{"page": {"1"}, "page_size": {"50"}}
	if bh := strings.TrimSpace(blockHint); bh != "" {
		q.Set("block_height", bh)
	}
	raw, resp := checkupScanGet(cc, "/index/tx_list", q)
	if err := checkupScanRespError(resp); err != nil {
		return nil, err
	}
	d := checkupDecodeObject(raw)
	if d == nil {
		return nil, nil
	}
	list, _ := d["list"].([]any)
	for _, x := range list {
		m, _ := x.(map[string]any)
		if m != nil && strings.EqualFold(checkupScalarText(m["tx_hash"]), hash) {
			return m, nil
		}
	}
	return nil, nil
}

func checkupFetchTxPair(cc *checkupCtx, r checkupChainReader, t checkupTarget) (checkupChainTx, map[string]any, error) {
	if r == nil {
		return checkupChainTx{}, nil, fmt.Errorf("链上客户端不可用")
	}
	ct, err := r.Tx(t.Address)
	if err != nil {
		return checkupChainTx{}, nil, fmt.Errorf("链上交易 %s: %w", t.Address, err)
	}
	if !ct.Found {
		return checkupChainTx{}, nil, fmt.Errorf("链上未找到交易 %s", t.Address)
	}
	item, err := fetchCheckupTxIndexItem(cc, t.Address, t.Label)
	if err != nil {
		return checkupChainTx{}, nil, err
	}
	return ct, item, nil
}

// ---------- 账户对账 ----------

// checkupErrCategory 取数失败归类:上游 scan 索引异常 → upstream,其余(本服务/链端)→ api_error。
func checkupErrCategory(err error) string {
	if errors.Is(err, errCheckupScanUpstream) {
		return CheckupCatUpstream
	}
	return CheckupCatAPIError
}

func checkupAccountVCConsistency(cc *checkupCtx, t checkupTarget) CheckupItem {
	it := checkupL2Item("account", t, "vc_compliance")
	mi, err := fetchCheckupScanAccount(cc, t.Address)
	if err != nil {
		it.Status = CheckupStatusFail
		it.Category = checkupErrCategory(err)
		it.Conclusion = "scan 取数失败: " + truncateErr(err)
		it.Evidence = map[string]any{"object": "account", "field": "vc_compliance", "address": t.Address, "error": err.Error(), "checkedAt": checkupNow()}
		return it
	}
	var list any
	if mi != nil {
		list = mi["holder_valid_compliance_list"]
	}
	it.Status = CheckupStatusSkip
	it.Conclusion = "索引仅返回有效凭证摘要列表(无 issuer/schema),无法逐条链上复核;作为可见盲区记录"
	it.Evidence = map[string]any{"object": "account", "field": "vc_compliance", "address": t.Address, "index": checkupEvidenceVal(list), "checkedAt": checkupNow()}
	return it
}

// reconcileAccounts 账户对账:balance / frozen / did_alias / vc_compliance。
func reconcileAccounts(cc *checkupCtx, tg checkupTargets) []CheckupItem {
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tg.Accounts)*4)
	for _, t := range tg.Accounts {
		addr := t.Address
		if addr == "" {
			continue
		}

		// 1) balance:mc.BalanceOf vs mil_info.balance
		items = append(items, reconcileL2Field(cc, "account", t, "balance", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			bal, err := r.MILBalance(addr)
			if err != nil {
				return nil, nil, fmt.Errorf("链上余额: %w", err)
			}
			mi, err := fetchCheckupScanAccount(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if mi == nil {
				return bal, nil, nil
			}
			return bal, mi["balance"], nil
		}))

		// 2) frozen:token.FrozenOf(mil) vs 索引冻结字段(索引未暴露 → skip)
		items = append(items, reconcileL2Field(cc, "account", t, "frozen", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			v, err := r.CallView("token", "FrozenOf", map[string]any{"token": milTokenAddress, "account": addr})
			if err != nil {
				return nil, nil, fmt.Errorf("链上冻结: %w", err)
			}
			frozen, err := checkupViewU64(v)
			if err != nil {
				return nil, nil, err
			}
			mi, err := fetchCheckupScanAccount(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if mi == nil {
				return frozen, nil, nil
			}
			fv, ok := checkupFirstPresent(mi, "frozen", "frozen_balance", "rpc_token_frozen", "mil_frozen")
			if !ok {
				return nil, nil, errCheckupIndexFieldAbsent
			}
			return frozen, fv, nil
		}))

		// 3) did_alias:链上 DID 文档完整名(DidName{alias,suffix} → "alias-后缀")
		//    vs mil_info.rpc_account.alias(都为空=pass)。
		//    链上存结构体、索引存拼接名,须先归一化再比,否则会因丢后缀误判脏数据。
		items = append(items, reconcileL2Field(cc, "account", t, "did_alias", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			v, err := r.CallView(vcFlowIdentityApp, "Document", map[string]any{"subject": addr})
			onAlias := ""
			switch {
			case err != nil:
				if isDidNotFoundErr(err.Error()) {
					// 链上无 DID:别名按空串
				} else {
					return nil, nil, fmt.Errorf("链上 DID 文档: %w", err)
				}
			case v != nil:
				if m, ok := v.(map[string]any); ok {
					onAlias = didDocumentFullName(m)
				} else if isDidNotFoundErr(checkupViewFailureMsg(v)) {
					// DID 未创建(view 失败载荷 1025)→ 空别名
				} else {
					return nil, nil, fmt.Errorf("链上 DID 文档: %s", checkupViewFailureMsg(v))
				}
			}
			mi, err := fetchCheckupScanAccount(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if mi == nil {
				return onAlias, nil, nil
			}
			rpc, _ := mi["rpc_account"].(map[string]any)
			idxAlias := ""
			if rpc != nil {
				idxAlias = checkupScalarText(checkupMapGetFold(rpc, "alias"))
				// 索引只暴露 did_name 结构、未填拼接名时,用结构自行还原完整名兜底
				if idxAlias == "" {
					if dn, ok := checkupMapGetFold(rpc, "did_name").(map[string]any); ok {
						idxAlias = didDocumentFullName(map[string]any{"alias": dn})
					}
				}
			}
			return onAlias, idxAlias, nil
		}))

		// 4) vc_compliance:摘要列表不可链上逐条复核 → 可见 skip
		items = append(items, checkupAccountVCConsistency(cc, t))
	}
	return items
}

// ---------- 代币对账 ----------

func checkupTokenMetaCanon(m map[string]any) string {
	if m == nil {
		return ""
	}
	name := strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "name")))
	symbol := strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "symbol")))
	dec := strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "decimals")))
	return name + "|" + symbol + "|" + dec
}

func checkupTokenMetaEmpty(m map[string]any) bool {
	if m == nil {
		return true
	}
	return strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "name"))) == "" &&
		strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "symbol"))) == "" &&
		strings.TrimSpace(checkupScalarText(checkupMapGetFold(m, "decimals"))) == ""
}

// reconcileTokens 代币对账:total_supply / metadata / holder_balance 抽样(上限 10)。
func reconcileTokens(cc *checkupCtx, tg checkupTargets) []CheckupItem {
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tg.Tokens)*4)
	for _, t := range tg.Tokens {
		addr := t.Address
		if addr == "" {
			continue
		}

		// 1) total_supply
		items = append(items, reconcileL2Field(cc, "token", t, "total_supply", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			v, err := r.CallView("token", "TotalSupply", map[string]any{"token": addr})
			if err != nil {
				return nil, nil, fmt.Errorf("链上 TotalSupply: %w", err)
			}
			sup, err := checkupViewU64(v)
			if err != nil {
				return nil, nil, err
			}
			li, err := fetchCheckupTokenIndexItem(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if li == nil {
				return sup, nil, nil
			}
			return sup, li["rpc_token_supply"], nil
		}))

		// 2) metadata:name|symbol|decimals 复合比较
		items = append(items, reconcileL2Field(cc, "token", t, "metadata", func() (any, any, error) {
			if r == nil {
				return nil, nil, fmt.Errorf("链上客户端不可用")
			}
			v, err := r.CallView("token", "Metadata", map[string]any{"token": addr})
			if err != nil {
				return nil, nil, fmt.Errorf("链上 Metadata: %w", err)
			}
			om, ok := v.(map[string]any)
			if !ok || om == nil {
				return nil, nil, fmt.Errorf("链上 Metadata 返回异常: %s", checkupViewFailureMsg(v))
			}
			onMeta := checkupTokenMetaCanon(om)
			li, err := fetchCheckupTokenIndexItem(cc, addr)
			if err != nil {
				return nil, nil, err
			}
			if li == nil {
				return onMeta, nil, nil
			}
			im, _ := li["rpc_token_metadata"].(map[string]any)
			if checkupTokenMetaEmpty(im) {
				return onMeta, nil, nil
			}
			return onMeta, checkupTokenMetaCanon(im), nil
		}))

		// 3) holder_balance 抽样
		holders, herr := fetchCheckupTokenHolderList(cc, addr)
		if herr != nil {
			it := checkupL2SkipItem("token", t, "holder_balance", checkupErrCategory(herr), "scan 持有人列表取数失败: "+truncateErr(herr), map[string]any{"error": herr.Error()})
			it.Status = CheckupStatusFail
			items = append(items, it)
			continue
		}
		if len(holders) == 0 {
			items = append(items, checkupL2SkipItem("token", t, "holder_balance", "", "持有人列表为空,无抽样样本", nil))
			continue
		}
		limit := len(holders)
		if limit > checkupTokenHolderSampleLimit {
			limit = checkupTokenHolderSampleLimit
		}
		for _, h := range holders[:limit] {
			holder := checkupScalarText(h["account"])
			if holder == "" {
				continue
			}
			field := "holder_balance." + holder
			items = append(items, reconcileL2Field(cc, "token", t, field, func() (any, any, error) {
				if r == nil {
					return nil, nil, fmt.Errorf("链上客户端不可用")
				}
				v, err := r.CallView("token", "BalanceOf", map[string]any{"token": addr, "account": holder})
				if err != nil {
					return nil, nil, fmt.Errorf("链上 BalanceOf: %w", err)
				}
				bal, err := checkupViewU64(v)
				if err != nil {
					return nil, nil, err
				}
				list, err := fetchCheckupTokenHolderList(cc, addr)
				if err != nil {
					return nil, nil, err
				}
				var idx any
				for _, row := range list {
					if checkupScalarText(row["account"]) == holder {
						idx = row["token_balance"]
						break
					}
				}
				return bal, idx, nil
			}))
		}
	}
	return items
}

// ---------- 区块对账 ----------

// checkupAllHex 判定字符串是否纯十六进制(大小写均可)。
func checkupAllHex(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// checkupCanonHash 把链上/索引两侧的区块哈希规范成同一可比形式。
//
// 现状(2026-12-21 体检实锤):链上侧是 32 字节 hex(如 f3890711…),
// 索引侧是 base58(btc 字母表)且已被小写化(如 hpffzwjc…)。直接比字符串必然不等,
// 曾被误判成 100% 脏数据。
//
// 小写化后的 base58 无法反解(大写/小写在 base58 里都是合法字符,信息已丢失),
// 所以统一规范成「小写 base58」:
//   - 64 位纯 hex → 按字节编码成 base58 再小写;
//   - 其余(base58,无论是否被小写化) → 原样小写。
//
// 两侧都走同一条路径,hex 与小写 base58 因此可以直接比较。
func checkupCanonHash(v any) string {
	orig := strings.TrimSpace(checkupScalarText(v))
	if len(orig) > 2 && (strings.HasPrefix(orig, "0x") || strings.HasPrefix(orig, "0X")) {
		orig = orig[2:]
	}
	if orig == "" {
		return ""
	}
	if len(orig) == 64 && checkupAllHex(orig) {
		if raw, err := hex.DecodeString(orig); err == nil {
			return strings.ToLower(base58.Encode(raw))
		}
	}
	return strings.ToLower(orig)
}

// reconcileBlocks 区块对账:hash / prev_hash / timestamp / tx_count;
// tx_hashes 因本地 RPC 区块头不含交易列表,显式声明为盲区。
func reconcileBlocks(cc *checkupCtx, tg checkupTargets) []CheckupItem {
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tg.Blocks)*5)
	for _, h := range tg.Blocks {
		hs := strconv.FormatUint(h, 10)
		t := checkupTarget{Kind: "block", Address: hs, Label: "#" + hs}

		items = append(items, reconcileL2Field(cc, "block", t, "hash", func() (any, any, error) {
			b, data, err := fetchCheckupBlockPair(cc, r, h)
			if err != nil {
				return nil, nil, err
			}
			rpc, _ := checkupMapGetFold(data, "rpc_block_height").(map[string]any)
			return checkupCanonHash(b.Hash), checkupCanonHash(checkupMapGetFold(rpc, "hash")), nil
		}))
		items = append(items, reconcileL2Field(cc, "block", t, "prev_hash", func() (any, any, error) {
			b, data, err := fetchCheckupBlockPair(cc, r, h)
			if err != nil {
				return nil, nil, err
			}
			rpc, _ := checkupMapGetFold(data, "rpc_block_height").(map[string]any)
			return checkupCanonHash(b.PrevHash), checkupCanonHash(checkupMapGetFold(rpc, "prev_hash")), nil
		}))
		items = append(items, reconcileL2Field(cc, "block", t, "timestamp", func() (any, any, error) {
			b, data, err := fetchCheckupBlockPair(cc, r, h)
			if err != nil {
				return nil, nil, err
			}
			rpc, _ := checkupMapGetFold(data, "rpc_block_height").(map[string]any)
			var idx any
			if rpc != nil {
				if v := checkupMapGetFold(rpc, "timestamp"); v != nil {
					idx = checkupStampMs(v)
				}
			}
			return b.TimestampMs, idx, nil
		}))
		items = append(items, reconcileL2Field(cc, "block", t, "tx_count", func() (any, any, error) {
			b, data, err := fetchCheckupBlockPair(cc, r, h)
			if err != nil {
				return nil, nil, err
			}
			var idx any
			if data != nil {
				idx = checkupMapGetFold(data, "tx_count")
			}
			return uint64(b.TxCount), idx, nil
		}))
		items = append(items, checkupL2SkipItem("block", t, "tx_hashes", CheckupCatBlind,
			"本地 RPC 区块头不含交易列表,无法按序与索引对比(已声明盲区)", nil))
	}
	return items
}

// ---------- 交易对账 ----------

func checkupNormTxStatus(v any) string {
	s := strings.ToLower(strings.TrimSpace(checkupScalarText(v)))
	if s == "" {
		return ""
	}
	switch {
	case strings.Contains(s, "suc"):
		return "success"
	case strings.Contains(s, "fail") || strings.Contains(s, "error"):
		return "failed"
	case strings.Contains(s, "pend"):
		return "pending"
	case strings.Contains(s, "pre"):
		return "failed"
	}
	s = strings.ReplaceAll(s, "_", "")
	if strings.Contains(s, "succ") || strings.Contains(s, "ok") {
		return "success"
	}
	return s
}

func checkupTxIndexPayer(item map[string]any) string {
	if item == nil {
		return ""
	}
	if p, ok := checkupMapGetFold(item, "payer").(map[string]any); ok {
		if a := checkupScalarText(checkupMapGetFold(p, "address")); a != "" {
			return a
		}
		if a := checkupScalarText(checkupMapGetFold(p, "account")); a != "" {
			return a
		}
	}
	if s := checkupScalarText(checkupMapGetFold(item, "payer")); s != "" && !strings.HasPrefix(s, "map[") {
		return s
	}
	return checkupScalarText(checkupMapGetFold(item, "payer_address"))
}

// reconcileTxs 交易对账:status / payer / timestamp / fee;
// 链上 RPC 交易回执不含区块高度/区块哈希,对应字段显式声明为盲区。
func reconcileTxs(cc *checkupCtx, tg checkupTargets) []CheckupItem {
	r := cc.chainReader()
	items := make([]CheckupItem, 0, len(tg.Txs)*6)
	for _, t := range tg.Txs {
		if t.Address == "" {
			continue
		}

		items = append(items, reconcileL2Field(cc, "tx", t, "status", func() (any, any, error) {
			ct, item, err := checkupFetchTxPair(cc, r, t)
			if err != nil {
				return nil, nil, err
			}
			var idx any
			if item != nil {
				idx = checkupNormTxStatus(checkupMapGetFold(item, "status"))
			}
			return ct.State, idx, nil
		}))
		items = append(items, reconcileL2Field(cc, "tx", t, "payer", func() (any, any, error) {
			ct, item, err := checkupFetchTxPair(cc, r, t)
			if err != nil {
				return nil, nil, err
			}
			if item == nil {
				return ct.Payer, nil, nil
			}
			return ct.Payer, checkupTxIndexPayer(item), nil
		}))
		items = append(items, reconcileL2Field(cc, "tx", t, "timestamp", func() (any, any, error) {
			ct, item, err := checkupFetchTxPair(cc, r, t)
			if err != nil {
				return nil, nil, err
			}
			var idx any
			if item != nil {
				v := checkupMapGetFold(item, "time")
				if v == nil {
					v = checkupMapGetFold(item, "tx_stamp_ms")
				}
				if v == nil {
					v = checkupMapGetFold(item, "timestamp")
				}
				if v != nil {
					idx = checkupStampMs(v)
				}
			}
			return ct.StampMs, idx, nil
		}))
		items = append(items, reconcileL2Field(cc, "tx", t, "fee", func() (any, any, error) {
			ct, item, err := checkupFetchTxPair(cc, r, t)
			if err != nil {
				return nil, nil, err
			}
			if item == nil {
				return ct.GasCharged, nil, nil
			}
			return ct.GasCharged, checkupMapGetFold(item, "fee"), nil
		}))

		items = append(items, checkupL2SkipItem("tx", t, "block_height", CheckupCatBlind,
			"RPC 交易回执不含区块高度(local API 亦未暴露),无法与索引核对(盲区候选)", nil))
		items = append(items, checkupL2SkipItem("tx", t, "block_hash", CheckupCatBlind,
			"RPC 交易回执不含区块哈希,无法与索引核对(盲区候选)", nil))
	}
	return items
}

// ---------- 盲区声明项 ----------

// checkupBlindItems 把 checkup_matrix.go 声明的盲区转成 Category=blind 的条目。
func checkupBlindItems() []CheckupItem {
	rows := checkupMatrixBlind()
	out := make([]CheckupItem, 0, len(rows))
	for _, row := range rows {
		obj := checkupScalarText(row["object"])
		field := checkupScalarText(row["field"])
		out = append(out, CheckupItem{
			ID:         "L2.blind." + obj + "." + field,
			Layer:      "L2",
			Group:      obj,
			Title:      obj + "." + field,
			Status:     CheckupStatusSkip,
			Category:   CheckupCatBlind,
			Conclusion: "盲区: " + checkupScalarText(row["reason"]),
			Evidence:   map[string]any{"declared": true, "index": row["index"], "reason": row["reason"]},
		})
	}
	return out
}

// ---------- L2 层注册 ----------

// runCheckupL2 L2 三方对账:账户 / 代币 / SFT / 区块 / 交易 + 盲区声明。
func runCheckupL2(cc *checkupCtx) []CheckupItem {
	tg := resolveCheckupTargets(cc)
	items := []CheckupItem{}
	items = append(items, reconcileAccounts(cc, tg)...)
	items = append(items, reconcileTokens(cc, tg)...)
	items = append(items, reconcileSFTs(cc, tg)...)
	items = append(items, reconcileBlocks(cc, tg)...)
	items = append(items, reconcileTxs(cc, tg)...)
	items = append(items, checkupBlindItems()...)
	return items
}

func init() {
	registerCheckupLayer(checkupLayerDef{
		Layer: "L2", Title: "三方对账", DefaultScheduled: true,
		Fn: runCheckupL2,
	})
}
