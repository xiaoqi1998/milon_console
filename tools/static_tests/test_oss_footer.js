const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const html = fs.readFileSync('static/index.html', 'utf8');
const source = fs.readFileSync('static/js/app.js', 'utf8');
assert.match(html.match(/<footer [^>]*id="ossFooter"[^>]*>/)[0], /\bhidden\b/);
const footer = {hidden: true};
const elements = {ossFooter: footer, ossPanel: {style:{}}, ossToggleBtn:{classList:{remove(){}}}};
const $ = id => elements[id] ||= {style:{}};
let next;
let rendered = 0;
let visible = false;
let error = false;
const ctx = {
  $, renderOssFingerprint(){rendered++;}, renderOssSteps(){},
  setTimeout(fn, ms){next = fn; assert.equal(ms, 300000);},
  async fetch(url) {
    if (error) throw new Error('offline');
    const data = url === '/api/version' ? {repoURL:'https://github.com/a/b'} : {public:visible, refreshMs:300000};
    return {ok:true, json:async()=>({data})};
  }
};
vm.runInNewContext(source.slice(source.indexOf('function ossShortCommit'), source.indexOf('function ossRepoDirName')),ctx);
vm.runInNewContext(source.slice(source.indexOf('async function loadVersionFooter'), source.indexOf('function toggleOssPanel')),ctx);
(async()=>{
  await ctx.loadVersionFooter();
  assert.equal(footer.hidden,true);
  assert.equal(rendered,0);
  visible = true;
  await next();
  assert.equal(footer.hidden,false);
  assert.equal(rendered,1);
  visible = false;
  await next();
  assert.equal(footer.hidden,true);
  visible = true;
  await next();
  error = true;
  await next();
  assert.equal(footer.hidden,true);
})().catch(err=>{console.error(err);process.exitCode=1;});
