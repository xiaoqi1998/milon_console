package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"milon-api-server/types"

	"github.com/milon-labs/milon-go-sdk/crypto"
	"github.com/pornin/go-fn-dsa/fndsa"
)

// ==================== 播种器:确定性派生 + 断点状态 ====================

// SeedPlanAccount 是运行期账户(计划 spec + 派生结果)。
type SeedPlanAccount struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Curve       string `json:"curve"`
	SubjectType string `json:"subjectType"`
	Alias       string `json:"alias"`
	AliasSuffix uint32 `json:"aliasSuffix"`
	AvatarURL   string `json:"avatarUrl"`

	PrivateKey string `json:"privateKey"`
	PublicKey  string `json:"publicKey,omitempty"`
	Address    string `json:"address,omitempty"`

	SK  crypto.SecretKeyer   `json:"-"`
	PUB *crypto.PublicKey    `json:"-"`
	ADR *crypto.Address      `json:"-"`
}

// SeedDeriveKey 确定性派生:privkey = sha256("{seed}:{role}:{name}")。
// 与 Python 版 accounts.derive_key 一致——两边可以互相接续同一批地址。
func SeedDeriveKey(seedPhrase, role, name string) string {
	sum := sha256.Sum256([]byte(seedPhrase + ":" + role + ":" + name))
	return hex.EncodeToString(sum[:])
}

// SeedFndsaKeyPair 是一次 fndsa512 确定性派生的产物。
type SeedFndsaKeyPair struct {
	PrivateKey string // 1281 字节 hex(2562 字符)
	PublicKey  string // 897 字节 base58
	Address    string
}

// SeedDeriveFndsaKeyPair fndsa512 确定性派生:fndsa.KeyGen 从 rng 恰读 32 字节
// 种子且 keygen_inner 对种子确定性——sha256("{seed}:{role}:{name}") 直接作种子
// 喂入 bytes.Reader 即可复现同一密钥对(与经典曲线同一条派生公式,断点续跑
// 语义不变)。Go SDK 无法从 fndsa512 私钥反推公钥,故派生时一次性带出三者。
func SeedDeriveFndsaKeyPair(seedPhrase, role, name string) (SeedFndsaKeyPair, error) {
	sum := sha256.Sum256([]byte(seedPhrase + ":" + role + ":" + name))
	signKey, verifyKey, err := fndsa.KeyGen(9, bytes.NewReader(sum[:]))
	if err != nil {
		return SeedFndsaKeyPair{}, fmt.Errorf("fndsa512 keygen: %w", err)
	}
	if len(signKey) != crypto.FnDsa512KeySize || len(verifyKey) != 897 {
		return SeedFndsaKeyPair{}, fmt.Errorf("fndsa512 keygen 长度异常: sk=%d pk=%d", len(signKey), len(verifyKey))
	}
	pub, err := crypto.NewPublicKeyFromBytes(verifyKey)
	if err != nil {
		return SeedFndsaKeyPair{}, fmt.Errorf("fndsa512 public key: %w", err)
	}
	addr, err := crypto.NewAddressFromPublicKey(pub)
	if err != nil {
		return SeedFndsaKeyPair{}, fmt.Errorf("fndsa512 address: %w", err)
	}
	return SeedFndsaKeyPair{
		PrivateKey: hex.EncodeToString(signKey),
		PublicKey:  pub.ToBase58(),
		Address:    addr.ToBase58(),
	}, nil
}

// SeedParseSecretKey 把 hex 私钥解析为 SDK SecretKeyer(曲线无关;
// 公钥派生时用 derivePublicKeyByType 指定曲线)。
func SeedParseSecretKey(privHex, curve string) (crypto.SecretKeyer, error) {
	return types.ParseSecretKey(privHex)
}

// SeedEnsureAccount 补齐 SK/publicKey/address(幂等)。地址派生必须走 SDK 口径:
// 同一 32 字节在不同曲线下地址不同,不本地臆造。fndsa512 特例:公钥无法从
// 私钥派生——自带 publicKey+address 时只装 SK;仅给私钥则明确报错。
func SeedEnsureAccount(acct *SeedPlanAccount) error {
	if acct.SK != nil && acct.PublicKey != "" && acct.Address != "" {
		return nil
	}
	sk, err := SeedParseSecretKey(acct.PrivateKey, acct.Curve)
	if err != nil {
		return fmt.Errorf("parse %s key: %w", acct.Name, err)
	}
	if acct.Curve == "fndsa512" {
		if acct.PublicKey == "" || acct.Address == "" {
			return fmt.Errorf("%s: fndsa512 无法从私钥派生公钥(Go SDK 未实现),须自带 publicKey 与 address", acct.Name)
		}
		pub, err := types.ParsePublicKey(acct.PublicKey)
		if err != nil {
			return fmt.Errorf("parse %s public key: %w", acct.Name, err)
		}
		adr, err := parseSeedAddress(acct.Address)
		if err != nil {
			return fmt.Errorf("parse %s address: %w", acct.Name, err)
		}
		acct.SK, acct.PUB, acct.ADR = sk, pub, adr
		return nil
	}
	if acct.SK == nil || acct.PublicKey == "" || acct.Address == "" {
		pub, err := derivePublicKeyByType(sk, acct.Curve)
		if err != nil {
			return fmt.Errorf("derive %s public key: %w", acct.Name, err)
		}
		addr, err := crypto.NewAddressFromPublicKey(pub)
		if err != nil {
			return fmt.Errorf("derive %s address: %w", acct.Name, err)
		}
		acct.SK = sk
		acct.PUB = pub
		acct.ADR = addr
		acct.PublicKey = pub.ToBase58()
		acct.Address = addr.ToBase58()
	}
	return nil
}

// parseSeedAddress 解析 base58 地址(types.ParseAddress 口径)。
func parseSeedAddress(addrStr string) (*crypto.Address, error) {
	addr, err := types.ParseAddress(addrStr)
	if err != nil {
		return nil, err
	}
	return &addr, nil
}

// SeedBuildAccounts 从计划派生全部运行期账户。
func SeedBuildAccounts(plan SeedPlan) (map[string]*SeedPlanAccount, error) {
	accts := map[string]*SeedPlanAccount{}
	reg := func(spec SeedAccountSpec, keyName string) error {
		name := keyName
		if name == "" {
			name = spec.Name
		}
		acct := &SeedPlanAccount{
			Name: name, Role: spec.Role, Curve: spec.Curve,
			SubjectType: spec.SubjectType, Alias: spec.Alias,
			AliasSuffix: spec.AliasSuffix, AvatarURL: spec.AvatarURL,
		}
		if spec.Curve == "fndsa512" {
			// fndsa512:派生时一次性带出私钥+公钥+地址(公钥无法事后反推)。
			pair, err := SeedDeriveFndsaKeyPair(plan.SeedPhrase, spec.Role, name)
			if err != nil {
				return err
			}
			acct.PrivateKey, acct.PublicKey, acct.Address = pair.PrivateKey, pair.PublicKey, pair.Address
		} else {
			acct.PrivateKey = SeedDeriveKey(plan.SeedPhrase, spec.Role, name)
		}
		if err := SeedEnsureAccount(acct); err != nil {
			return err
		}
		accts[name] = acct
		return nil
	}
	if err := reg(plan.Admin, ""); err != nil {
		return nil, err
	}
	for _, u := range plan.Users {
		if err := reg(u, ""); err != nil {
			return nil, err
		}
	}
	for _, i := range plan.Issuers {
		if err := reg(i, ""); err != nil {
			return nil, err
		}
	}
	for _, ms := range plan.Multisig {
		spec := SeedAccountSpec{Name: ms.Name, Role: "multisig", Curve: ms.Curve,
			SubjectType: "Personal", Alias: ms.Alias, AliasSuffix: ms.AliasSuffix}
		if err := reg(spec, ms.Name); err != nil {
			return nil, err
		}
	}
	for _, tk := range plan.Tokens {
		spec := SeedAccountSpec{Name: tk.Symbol, Role: "token", Curve: "fndsa512"}
		if err := reg(spec, tk.Symbol); err != nil {
			return nil, err
		}
	}
	for _, cm := range plan.Compliance {
		spec := SeedAccountSpec{Name: cm.Symbol, Role: "token", Curve: "fndsa512"}
		if err := reg(spec, cm.Symbol); err != nil {
			return nil, err
		}
	}
	for _, s := range plan.Sfts {
		spec := SeedAccountSpec{Name: s.Key, Role: "sft", Curve: "fndsa512"}
		if err := reg(spec, s.Key); err != nil {
			return nil, err
		}
	}
	return accts, nil
}

// ==================== 断点状态 ====================

// SeedState 断点续跑状态:{module: {stage: data}}。
// v2:模块键实际存储为 "<prefix>:<module>",prefix=configHash——
// 同配置续跑幂等,改配置自动开新命名空间(规格 §5)。
type SeedState struct {
	data   map[string]map[string]any
	path   string
	prefix string
}

// UsePrefix 设置命名空间前缀(模块键变为 "<prefix>:<module>")。
func (s *SeedState) UsePrefix(prefix string) { s.prefix = prefix }

func (s *SeedState) key(module string) string {
	if s.prefix == "" {
		return module
	}
	return s.prefix + ":" + module
}

// IsDone 判断某模块某阶段是否已完成。
func (s *SeedState) IsDone(module, stage string) bool {
	_, ok := s.data[s.key(module)][stage]
	return ok
}

// Get 取某阶段产物数据。
func (s *SeedState) Get(module, stage string) any {
	return s.data[s.key(module)][stage]
}

// Mark 标记阶段完成并记录产物。
func (s *SeedState) Mark(module, stage string, data any) {
	k := s.key(module)
	if s.data[k] == nil {
		s.data[k] = map[string]any{}
	}
	s.data[k][stage] = data
}

// LoadSeedState 读取状态文件;缺失/损坏视为空。
func LoadSeedState(path string) *SeedState {
	st := &SeedState{data: map[string]map[string]any{}, path: path}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		var parsed map[string]map[string]any
		if json.Unmarshal(raw, &parsed) == nil && parsed != nil {
			st.data = parsed
		}
	}
	return st
}

// Reset 清空全部标记(等价 Python --reset)。
func (s *SeedState) Reset() {
	s.data = map[string]map[string]any{}
}

// Data 只读视图(快照用)。
func (s *SeedState) Data() map[string]map[string]any {
	return s.data
}

// DeleteKey 删除整个模块键(如 "abc123:actions")。数据集删除用。
func (s *SeedState) DeleteKey(key string) {
	delete(s.data, key)
}

// DeleteStageIn 删除指定模块键下的单个阶段(moduleKey 为完整键,如 "abc123:actions")。
func (s *SeedState) DeleteStageIn(moduleKey, stage string) {
	if m := s.data[moduleKey]; m != nil {
		delete(m, stage)
	}
}

// DeleteStage 删除当前命名空间下某模块的单个阶段(带 prefix)。
func (s *SeedState) DeleteStage(module, stage string) {
	if m := s.data[s.key(module)]; m != nil {
		delete(m, stage)
	}
}

// seedStateMu 全局状态文件互斥:seed_state.json 曾是无锁 load-modify-save
// 多写者模型(runner 每步全量 Save,删除端点/链观测各自 Load→改→全量覆盖),
// 跑 A 数据集时删 B 会被 runner 下一次覆盖回滚,runner 新写的键也会被删除
// 端点丢掉(审查缺陷 D-02)。所有「Load→改→Save」序列必须经 seedStateMu
// 序列化;runner 的长命实例改走 SaveMerged(合并式保存)。
var seedStateMu sync.Mutex

// mutateSeedStateFile 在全局锁内执行 load→mutate→save。HTTP 端点与轮询器
// 的状态改动一律走这里,不再裸 LoadSeedState+Save。
func mutateSeedStateFile(path string, fn func(st *SeedState)) error {
	seedStateMu.Lock()
	defer seedStateMu.Unlock()
	st := LoadSeedState(path)
	fn(st)
	return st.Save()
}

// SaveMerged 合并式保存(长命实例专用):在全局锁内重新读盘,以磁盘为底,
// 只覆盖「磁盘上仍在的键」与「本实例自己命名空间的键」;磁盘上已消失且非
// 自己命名空间的键视为被其他写者删除,从内存一并丢弃——删除数据集不再被
// 回滚,其他写者(链观测等)的新键也不再被覆盖。单次调用成本是多一次全量
// 解析,换的是与删除端点/轮询器的并发正确性。
func (s *SeedState) SaveMerged() error {
	seedStateMu.Lock()
	defer seedStateMu.Unlock()
	disk := LoadSeedState(s.path)
	own := s.prefix // 自己命名空间的键前缀;空 prefix 实例(工具场景)保持全量覆盖语义
	if own != "" {
		own += ":"
	}
	for k, v := range s.data {
		if _, onDisk := disk.data[k]; onDisk || own == "" || strings.HasPrefix(k, own) {
			disk.data[k] = v
		}
	}
	s.data = disk.data
	return s.Save()
}

// Save 原子落盘(tmp + rename),不留半截文件。
func (s *SeedState) Save() error {
	raw, err := seedMarshalIndent(s.data)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	// 0600:state 文件持多签 PQ 明文私钥(owner+signers,审查 D13/D21)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
