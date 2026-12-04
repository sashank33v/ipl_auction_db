import {test} from 'node:test';
import assert from 'node:assert/strict';
import {channelURL,featuredPool,sampleFeatured,connectionRows} from '../src/companion.js';
import {ROSTER} from '../src/featured-roster.js';
test('existing roster has 543 entries; preview caps at 10 unique sample rows without altering source',()=>{
 assert.equal(ROSTER.length,543);
 const p=featuredPool(ROSTER,null);const s=sampleFeatured(p,()=>.41);assert.equal(s.length,10);assert.equal(new Set(s).size,10);assert.equal(p.length,543);assert.equal(s[0].base_price,undefined);
});
test('server prices and active flag used, names matched by country and aliases, room category wins',()=>{
 const roster=[{name:'Joshua Little',alias:'Josh Little',country:'Ireland',cap:'Capped',photo:'/assets/players/joshua-little.webp'}];
 const master=[{id:'1',full_name:'Josh Little',country:'Ireland',is_active:true,base_price:'0.75',profile_image_url:'/assets/players/josh-little.webp'},{id:'2',full_name:'Josh Little',country:'India',is_active:true},{id:'3',full_name:'Josh Little',country:'Ireland',is_active:false}];
 const p=featuredPool(roster,master,[{player_id:'1',auction_category:'CAPPED_BOWLER'}]);assert.equal(p.length,1);assert.equal(p[0].base_price,'0.75');assert.equal(p[0].auction_category,'CAPPED_BOWLER');assert.equal(p[0].profile_image_url,master[0].profile_image_url);
});
test('Discord URL accepts only real channel URL format, rejects other origins and credentials',()=>{
 const valid='https://discord.com/channels/123456789012345678/234567890123456789';assert.equal(channelURL(valid),valid);
 for(const u of ['javascript:alert(1)','https://discord.com.evil.test/channels/123456789012345678/234567890123456789','http://discord.com/channels/123456789012345678/234567890123456789','https://user@discord.com/channels/123456789012345678/234567890123456789',valid+'?token=x','https://discord.com/channels/@me'])assert.equal(channelURL(u),'');
});
test('connection status only shown as connected when auction snapshot fresh',()=>{
 const t=[{franchise_code:'MI',participant_id:'p1'}],m=[{id:'p1',connection_status:'CONNECTED',username:'Owner'}];assert.equal(connectionRows(t,m,true)[0].state,'Connected');assert.equal(connectionRows(t,m,false)[0].state,'Unknown');assert.equal(connectionRows(t,[],true)[0].state,'Unknown');
});
