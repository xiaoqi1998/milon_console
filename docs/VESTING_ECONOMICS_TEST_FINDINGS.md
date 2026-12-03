# 代币经济学(Vesting 释放)正确性验证 — 结论报告

> 2026-11-04 · devNet · 链上实测 + 独立 oracle 对拍
> 测试主角:22KH61Wc2k7NxC1JeYLw6z3TSy1t(VC 颁发机构,ed25519)

## 一、怎么判"释放正确"——方法论

**核心原则:期望值必须来自独立的第二份实现(oracle),不能拿链自己的返回值自我印证。**

1. 先把释放公式钉死成规格(oracle,`tools/vesting_oracle.py`);
2. 用 oracle 算出每个时刻的期望值,与链上 `VestingClaimable` 逐点对拍(零容差,时钟边界 ±2s 区间容差);
3. 行为对拍:每次 Claim 后 **余额增量 == oracle 新释放增量**(不是可领总量);
4. 不变量随时成立:Σclaimed + remaining == total、单调不减、放满恰好 == total。

## 二、实测钉死的释放公式

```
per = (total − initial) ÷ periods        // 整数除,不整除时末期吸收余数
e   = now − start − initial_period_seconds

e < 0  → 可领 0                            // 首释是 cliff:start 不放款
e ≥ 0  → cumulative = initial + per × min(periods, ⌊e / period_seconds⌋)
           放满(periods 期到)恰好 = total
可领   = cumulative − claimed(下限 0)
```

边界语义(全部实测):
- **首释是 cliff**:`start` 时刻放 0,`start + initial_period_seconds` 整点放 initial;
- **每期边界含端点**:`e = k×period` 整点即放第 k 期;
- **零首释**(initial=0):cliff 处放 0,第一期在 `cliff + period`;
- **零 cliff**(initial_period=0):`start` 整点即放首释;
- **不整除余数**:每期固定 `⌊(total−initial)/periods⌋`,**末期补余数**——不滞留、不超发。

### 验证覆盖(3 轮全绿)

| 轮次 | 数据 | 结果 |
|---|---|---|
| oracle 单测 | 21 用例(边界±1ms/不整除/零首释/零cliff/饱和/幂等) | 21/21 |
| 链上对拍(verify_vesting.py) | 3 领取人 × 65s 采样 + Claim + 幂等 + 事件 | 140/140 |
| 主角账号数据(gen_userdata_vesting.py) | 代币 VRW + 4 计划 + 4 领取 | 20/20 |
| 负例批次(verify_vesting_negative.py) | 537/538/539/540/541 错误码 | 7/9(2 项=真发现,见下) |

主角账号数据终态:`total=710, remaining=0, claimed=[500,100,20,90]` ✅ 守恒。

## 三、真发现(文档与链行为不符,属边界语义)

1. **不整除定义被链接受,不报 537**
   文档(`idl_method_docs.go:151`)称"首释 + 期数×每期须与总额一致(537)"。实测 `(100−10)/7` 不整除照常创建,余数 6 末期补足,总额守恒。→ **无超发/滞留风险**,但文档描述过时,537 实际只拦 `periods=0`/`period_seconds=0`/`initial∉[0,total]`/`start 在过去`。
2. ~~同参数重复创建不报 539~~ **（已于 2026-11-05 推翻，见第六节）**
   旧结论是"seed 疑似含随机成分"。实际是 `start_at_ms` 也参与派生：两次调用的 `start_at_ms` 各自独立计算（`now + 25000`），毫秒级不同 → vesting_id 不同，故都成功。**含 `start_at_ms` 在内完全同参时，第二笔稳定报 539 `vesting id already used`**。
3. **`ClaimVesting` 的 `sponsor: true` 不能直接用**
   `paymentMode: sponsored` 报"requires signer <claimant>"(需赞助池注册前置);领款人零 gas 时统一报 513 余额不足。实际用法:领款人自备少量 gas(或走赞助池注册流程)。
4. **链上时间源**:VestingClaimable 走节点时钟,与直连 RPC 链头时间可能错位(实测链头停滞 450s 期间可领照常推进)。对拍须用墙钟 + 边界区间容差,不能用链头时间戳。

## 四、交付物

| 文件 | 内容 |
|---|---|
| `tools/vesting_oracle.py` | 独立 oracle(公式 + 537 校验),TDD 21 用例全绿 |
| `tools/test_vesting_oracle.py` | oracle 单测(红→绿→重构) |
| `tools/probe_vesting_semantics.py` | 语义探针(反推公式用) |
| `tools/probe_vesting_plan_name.py` | 探针:计划名称能否重复(同笔同名/跨笔同名/全同参 539/name 边界) |
| `tools/probe_vesting_seed_inputs.py` | 探针:vesting_id(seed) 由哪些输入派生 |
| `tools/verify_vesting.py` | 链上对拍执行器(采样+Claim+不变量+事件) |
| `tools/verify_vesting_negative.py` | 负例批次(537/538/539/540/541) |
| `tools/gen_userdata_vesting.py` | 主角账号数据生成器(代币+计划+领取) |
| `userdata_vesting_dataset.json` | 你的账号数据集(58 采样点 + 4 笔领取 + 终态) |
| `vesting_probe_report.json` / `vesting_verify_report.json` / `vesting_negative_report.json` / `userdata_vesting_report.json` | 各轮原始报告 |

## 五、复跑方式

```bash
# oracle 单测
/d/miniconda/python.exe -m pytest tools/test_vesting_oracle.py -q
# 链上对拍(约 2 分钟,建新 vesting)
/d/miniconda/python.exe tools/verify_vesting.py
# 负例批次
/d/miniconda/python.exe tools/verify_vesting_negative.py
# 你的账号再生成一轮数据(幂等,可重复跑)
/d/miniconda/python.exe tools/gen_userdata_vesting.py
```

后续可扩展:同方法论测 Gift(红包托管,自带 `GiftEscrowInvariantViolation` 不变量)、Faucet(冷却/额度)、Staking——公式先行、oracle 对拍、边界±1ms、事件对账,四件套不变。

## 六、追加实测:计划名称(name)可以重复吗(2026-11-05)

**结论:可以重复。`name` 只是每行领取人的展示标签,完全不参与 Vesting 的身份/唯一性判定;唯一性由 `vesting_id`(派生自 seed)保证,而 seed 的输入里没有 name。**

### 6.1 四组对照(devNet 实测,`tools/probe_vesting_plan_name.py`)

| 组 | 场景 | 结果 |
|---|---|---|
| A | **同一笔** `CreateVesting` 内两个领取人 name 都叫 `same-plan-name` | ✅ 成功;链上 `VestingInfo` 回读 `names=['same-plan-name','same-plan-name']`,两行都保留 |
| B | **两笔交易**同名同参,仅 `start_at_ms` 差 5s | ✅ 都成功,`vesting_id` 不同(`22p2K…` / `2LWT…`) |
| C | 两笔**完全同参**(含 `start_at_ms`,精确到毫秒) | ✅ 第一笔成功;**第二笔 539 `vesting id already used: z7qCnQ…`** |
| D | name 传 `""` | ❌ 537 `invalid vesting definition: plan name must not be empty` |
| D | name 传 200 字符 | ✅ 成功(实测无长度上限拒绝) |

### 6.2 seed 派生输入(逐项对照,`tools/probe_vesting_seed_inputs.py`)

固定 `start_at_ms`,每次只改一个输入:

| 变更项 | 是否产生新 `vesting_id` | 说明 |
|---|---|---|
| `name`(E1) | ✅ 新 id | **name 参与派生但不做唯一约束**——改名字等于换了一个计划 |
| `total/initial/periods`(E2/E5) | ✅ 新 id | 金额与期数参与 |
| 领取人地址(E3) | ✅ 新 id | 地址参与 |
| recipients **顺序调换**(E4) | ✅ 新 id | 顺序参与(说明是顺序敏感的整体编码,不是集合) |

⇒ **539 的触发条件只有一条:creator + token + start_at_ms + recipients 全字段完全一致。** 只要 `start_at_ms` 不同(哪怕差 1 毫秒),就是两个独立 plan。

### 6.3 实操含义

- **想要多个计划同名** —— 直接同名即可,无需加后缀区分,链上不会冲突;
- **"重复创建"报 539 了** —— 不是名字撞了,而是**同一 creator + 同一 token + 同一 start_at_ms + 同一份 recipients 名单**重复提交(典型成因:重试逻辑复用了同一个计算好的 `start_at_ms`)。改 `start_at_ms` 或改任意一个字段即可;
- **`name` 不能为空串**(537),但可以是任意长度的普通字符串;实测中文 + 空格名正常接受;
- 计划名称**不是全局唯一键**,所以**同名不同内容的两个 plan 在链上无法靠 name 区分**,产品侧若要"计划名唯一"必须自己加应用层约束。

### 6.4 本轮补测:537 的完整触发分支

| 输入 | 结果 |
|---|---|
| `total=10, initial=10, periods=1` | ❌ 537 `period and remaining amount must be positive` |
| `total=10, initial=10, periods=100` | ❌ 537 同上(per=0) |
| `total=5, initial=10` | ❌ 537 `initial amount exceeds total` |
| `total=11, initial=10, periods=1` | ✅ 通过(per=1) |
| `name=""` | ❌ 537 `plan name must not be empty` |
| `name` 200 字符 / 中文带空格 | ✅ 通过 |

**537 一共 6 条分支**:`periods=0`、`period_seconds=0`、`initial>total`、**`(total−initial)//periods==0`**、`start` 在过去、`name` 为空。
其中后两条(per=0 与 name 空)是旧文档没有记录的——尤其 **`total == initial`(首释即全部释放)会被拒**,想做"一次性释放"必须留 `initial < total` 的差额,或改用 `Gift`/直接转账。
