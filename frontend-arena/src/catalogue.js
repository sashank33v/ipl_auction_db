import {cents} from './api.js';
const catList=v=>Array.isArray(v)?v:[];
const catNorm=v=>String(v??'').normalize('NFKC').trim().replace(/\s+/g,' ').toLowerCase();
const catKey=(name,country)=>catNorm(name)+'|'+catNorm(country);
// Master endpoint has no eligibility/category field. Saved roster is a scouting preview, never a prepared queue.
export function catalogueRows({roster=[],master=[],queue=[],waiting=false,completed=false,result=null,squads=[],teams=[],currentId=null,fresh=false}={}){
 if(completed){if(result?.status!=='COMPLETED')return {source:'unavailable',rows:[]};return {source:'frozen',rows:[...catList(result.teams).flatMap(t=>catList(t.squad).map(p=>({...p,id:p.room_player_id,status:'SOLD',franchise_code:t.franchise_code}))),...catList(result.unsold_players).map(p=>({...p,id:p.room_player_id,status:'UNSOLD'}))]};}
 const lookup=new Map();for(const p of master){const k=catKey(p.full_name,p.country);lookup.set(k,lookup.has(k)?null:p)}
 if(waiting&&!queue.length){return {source:'preview',rows:roster.map((r,i)=>{const matches=new Set([r.name,r.alias].filter(Boolean).map(n=>lookup.get(catKey(n,r.country))).filter(p=>p?.is_active===true));const p=matches.size===1?[...matches][0]:null;return {id:'preview-'+i,player_id:p?.id,full_name:p?.full_name||r.name,country:p?.country||r.country,role:p?.role||r.role,profile_image_url:p?.profile_image_url||r.photo,base_price:p?.base_price,roster_cap:r.cap,status:'PREVIEW',is_overseas:p?.is_overseas};})};}
 const byMaster=new Map(master.map(p=>[p.id,p])),purchases=new Map(squads.map(s=>[s.room_player_id,s])),franchises=new Map(teams.map(t=>[t.id,t.franchise_code]));
 return {source:queue.length?'room':'unavailable',rows:queue.map(q=>{const id=q.room_player_id||q.id,p=byMaster.get(q.player_id),sale=purchases.get(id);let status=q.status;if(fresh){if(sale)status='SOLD';else if(currentId===id)status='IN_AUCTION';else if(status==='IN_AUCTION')status='SYNCING';}return {...p,...q,id,status,profile_image_url:q.profile_image_url||p?.profile_image_url,franchise_code:sale?franchises.get(sale.team_id):undefined,purchase_price:sale?.purchase_price};})};
}
export function filterCatalogue(rows,f={}){
 const q=catNorm(f.query),match=catList(rows).filter(p=>(!q||catNorm([p.full_name,p.country,p.role].join(' ')).includes(q))&&(!f.status||f.status===p.status)&&(!f.role||f.role===p.role)&&(!f.country||f.country===p.country)&&(!f.category||f.category===(p.auction_category||p.roster_cap))&&(!f.team||f.team===p.franchise_code));
 const amount=(p,k)=>cents(p[k]);const priceOrder=(a,b,k,dir)=>{const x=amount(a,k),y=amount(b,k);return x===null?(y===null?0:1):y===null?-1:dir*(x-y)};
 return match.sort((a,b)=>{let n=0;if(f.sort==='base-high')n=priceOrder(a,b,'base_price',-1);if(f.sort==='base-low')n=priceOrder(a,b,'base_price',1);if(f.sort==='sold-high')n=priceOrder(a,b,'purchase_price',-1);return n||String(a.full_name||'').localeCompare(String(b.full_name||''));});
}
export function cataloguePage(rows,page,size=24){const pages=Math.max(1,Math.ceil(rows.length/size)),index=Math.min(pages-1,Math.max(0,Number.isInteger(page)?page:0));return {index,pages,items:rows.slice(index*size,(index+1)*size)};}
