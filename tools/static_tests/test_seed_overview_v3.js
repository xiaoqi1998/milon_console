// tools/static_tests/test_seed_overview_v3.js
const fs = require('fs');
const path = require('path');
const src = fs.readFileSync(path.join(__dirname, '../../static/js/seed_overview.js'), 'utf8');

let failed = 0;
if (src.includes('buildSeedCfg(')) { console.error('仍引用不存在的 buildSeedCfg()'); failed++; }
if (/\{\s*config\s*:/.test(src)) { console.error('仍在发送 {config: ...} 请求体'); failed++; }
if (!src.includes('entities')) { console.error('未消费 /dataset 的 entities 字段'); failed++; }
if (!src.includes('seedRenderDatasetEntities')) { console.error('缺实体视图渲染函数'); failed++; }
if (failed) { console.error(`\n${failed} 项失败`); process.exit(1); }
console.log('test_seed_overview_v3: 全部通过');
