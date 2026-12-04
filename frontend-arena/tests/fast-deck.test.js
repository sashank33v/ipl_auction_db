import {test} from 'node:test';
import assert from 'node:assert/strict';
import {quickRaises,bidBounds} from '../src/custom-bid.js';
import {roomAccess,oauthURL} from '../src/discord-room.js';
test('quick amounts use fresh minimum and respect purse',()=>{assert.deepEqual(quickRaises(bidBounds('0.80','1.40',false)),[{delta:25,amount:105},{delta:50,amount:130}]);assert.deepEqual(quickRaises(bidBounds('1.00','1.00',true)),[]);assert.deepEqual(quickRaises(null),[])});
test('private channel only after confirmed linked access',()=>{const d={linked:true,access_granted:true,state:'READY',discord_url:'https://discord.com/channels/123456789012345678/123456789012345679'};assert.equal(roomAccess(d),d.discord_url);assert.equal(roomAccess({...d,access_granted:false}),'');assert.equal(roomAccess({...d,state:'CLEANING'}),'');assert.equal(roomAccess({...d,discord_url:'https://discord.com/channels/@me'}),'')});
test('OAuth only accepts Discord authorization endpoint',()=>{assert.ok(oauthURL('https://discord.com/oauth2/authorize?state=test'));assert.equal(oauthURL('https://evil.example/oauth2/authorize'),'');assert.equal(oauthURL('https://discord.com/channels/@me'),'')});
