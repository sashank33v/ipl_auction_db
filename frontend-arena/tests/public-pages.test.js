import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync, readdirSync, existsSync} from 'node:fs';
import {publicFooter} from '../src/public-footer.js';
const dir=new URL('../pages/',import.meta.url);
const expected=['about','how-to-play','auction-rules','terms','privacy','cookies','disclaimer','faq','contact','report','community','credits'];
test('all twelve public documents are reachable from homepage footer',()=>{
 const footer=publicFooter();for(const slug of expected){assert.match(footer,new RegExp(`href="pages/${slug}\\.html"`));assert.ok(existsSync(new URL(slug+'.html',dir)));}
 assert.equal(new Set([...footer.matchAll(/href="pages\/([\w-]+)\.html"/g)].map(m=>m[1])).size,12);
});
for(const slug of expected)test(`${slug}: public semantic page, navigation, local links and no scripts`,()=>{
 const url=new URL(slug+'.html',dir),s=readFileSync(url,'utf8');assert.match(s,/<html lang="en">/);assert.match(s,/<main id="public-main"/);assert.equal((s.match(/<h1>/g)||[]).length,1);assert.match(s,/<title>[^<]+— ARENA<\/title>/);assert.match(s,/href="\.\.\/index\.html"/);assert.match(s,/aria-current="page"/);assert.doesNotMatch(s,/<script\b|<form\b|\sonclick=/i);
 for(const [,href] of s.matchAll(/href="([^"]+)"/g)){if(href.startsWith('#')||href.startsWith('https://'))continue;assert.ok(existsSync(new URL(href.split('?')[0],url)),`${slug}: broken ${href}`);}
});
test('homepage only mounts expanded footer, preserves existing nonhome footer and index loads scoped CSS',()=>{const app=readFileSync(new URL('../src/app.js',import.meta.url),'utf8');assert.ok(app.includes("S.page==='home'?`<div class=\"public-home-footer\">${publicFooter()}</div>`"));assert.ok(app.includes('<footer class="footer">ARENA'));assert.match(readFileSync(new URL('../index.html',import.meta.url),'utf8'),/public-pages\.css\?v=F11\.10/);});
test('rule page contains current budget, thresholds and timing; FAQ native details',()=>{const s=readFileSync(new URL('auction-rules.html',dir),'utf8');for(const x of ['₹120 crore','18–25','₹0.05 Cr','₹0.10 Cr','₹0.25 Cr','15 seconds','7 seconds','3 seconds'])assert.ok(s.includes(x),x);assert.match(readFileSync(new URL('faq.html',dir),'utf8'),/<details class="public-faq">/);});
