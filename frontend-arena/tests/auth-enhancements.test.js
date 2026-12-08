import {test} from 'node:test';
import assert from 'node:assert/strict';
import {googleAuthorizeURL,authReturn,matchingPassword,canOpenAdminDashboard,usernameChangeBody} from '../src/auth-enhancements.js';
test('Google authorization only accepts trusted exact endpoint',()=>{
 const url='https://accounts.google.com/o/oauth2/v2/auth?response_type=code&state=abc';assert.equal(googleAuthorizeURL(url),url);
 for(const bad of ['https://accounts.google.com.evil.test/o/oauth2/v2/auth?response_type=code','https://user:pass@accounts.google.com/o/oauth2/v2/auth?response_type=code','http://accounts.google.com/o/oauth2/v2/auth?response_type=code','https://accounts.google.com/anything?response_type=code','https://accounts.google.com/o/oauth2/v2/auth?response_type=token','javascript:alert(1)'])assert.equal(googleAuthorizeURL(bad),'');
});
test('reset return tokens and Google status are narrowly parsed',()=>{
 const token='a'.repeat(64);assert.deepEqual(authReturn('#arena-reset='+token),{kind:'reset',token});assert.deepEqual(authReturn('#arena-reset=bad'),{kind:'reset',token:''});assert.deepEqual(authReturn('#arena-google=username'),{kind:'google',value:'username'});assert.deepEqual(authReturn('#arena-google=evil'),{kind:'google',value:'failed'});assert.equal(authReturn('#other'),null);
});
test('matching password uses backend byte limit',()=>{assert.equal(matchingPassword('password1','password1'),true);assert.equal(matchingPassword('password1','password2'),false);assert.equal(matchingPassword('1234567','1234567'),false);assert.equal(matchingPassword('😀'.repeat(19),'😀'.repeat(19)),false);assert.equal(matchingPassword('x'.repeat(72),'x'.repeat(72)),true)});

test('Admin Dashboard visibility requires explicit authenticated admin flag',()=>{
 assert.equal(canOpenAdminDashboard({id:'admin',is_admin:true}),true);
 for(const user of [null,undefined,{}, {is_admin:false},{is_admin:'true'},{is_admin:1},{username:'sashank'},{email:'sashank@example.com'}])assert.equal(canOpenAdminDashboard(user),false);
});

test('Username change sends only a trimmed username and rejects invalid names',()=>{
 assert.deepEqual(usernameChangeBody('  Arena fan  '),{username:'Arena fan'});
 assert.deepEqual(usernameChangeBody('😀'.repeat(50)),{username:'😀'.repeat(50)});
 for(const bad of [null,'','  ','x'.repeat(51),'😀'.repeat(51),'bad\nname','bad\tname','bad\u0000name'])assert.throws(()=>usernameChangeBody(bad));
});
