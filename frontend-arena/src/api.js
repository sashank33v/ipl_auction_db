import {API_ORIGIN} from './config.js';
export class APIError extends Error {constructor(status,message){super(message);this.status=status}}
export async function api(path,method='GET',body){const res=await fetch(API_ORIGIN+path,{credentials:'include',method,headers:body===undefined?{}:{'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),signal:AbortSignal.timeout(30000)});const raw=await res.text();let data;try{data=JSON.parse(raw)}catch{data=raw}if(!res.ok)throw new APIError(res.status,typeof data==='string'?data.trim():data?.message||data?.error||`Request failed (${res.status})`);return data}
export const wsURL=id=>API_ORIGIN.replace(/^http/,'ws')+'/ws/auctions/'+encodeURIComponent(id);
export function photoURL(path){try{const u=new URL(path,API_ORIGIN);return u.origin===new URL(API_ORIGIN).origin&&/^\/assets\/players\/[a-z0-9-]+\.webp$/.test(u.pathname)?u.href:''}catch{return ''}}
export function cents(s){if(!/^\d+(\.\d{1,2})?$/.test(String(s)))return null;const [a,b='']=String(s).split('.');const n=Number(a)*100+Number(b.padEnd(2,'0'));return Number.isSafeInteger(n)?n:null}
export const decimal=n=>(n/100).toFixed(2);
