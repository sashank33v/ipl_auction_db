// Uses the existing Discord companion service through a same-origin proxy.
import {channelURL} from './companion.js';
export function roomAccess(s){return s?.access_granted===true&&s?.linked===true&&['READY','ARCHIVED'].includes(s.state)?channelURL(s.discord_url):''}
export function oauthURL(value){try{const u=new URL(value);return u.origin==='https://discord.com'&&u.pathname==='/oauth2/authorize'&&!u.username&&!u.password?u.href:''}catch{return ''}}
export async function discordAPI(path,method='GET'){
 const r=await fetch('/discord/'+path,{method,credentials:'same-origin',cache:'no-store',signal:AbortSignal.timeout(8000)});
 let data;try{data=await r.json()}catch{throw Error('Discord companion unavailable')}
 if(!r.ok)throw Error(data?.error||'Discord companion unavailable');return data;
}
