import {cents} from './api.js';
import {warData,purchaseRecords,ROLES,roleGroup} from './war-room.js';
const arr=x=>Array.isArray(x)?x:[];
const sumMoney=values=>values.every(v=>v!==null)?values.reduce((a,b)=>a+b,0):null;
export function confirmedResult(r,auctionId,roomId){return !!(r&&r.status==='COMPLETED'&&r.auction_id===auctionId&&r.room_id===roomId&&Array.isArray(r.teams)&&Array.isArray(r.unsold_players));}
export function resultSummary(r){
 const teams=warData({result:r}),records=purchaseRecords(teams),sold=records.all,unsold=arr(r?.unsold_players);
 const roles=ROLES.map(name=>({name,sold:sold.filter(p=>p.group===name).length,unsold:unsold.filter(p=>roleGroup(p.role)===name).length,spent:sumMoney(sold.filter(p=>p.group===name).map(p=>cents(p.purchase_price)))}));
 const unknown=sold.filter(p=>typeof p.is_overseas!=='boolean').length;
 const overseas=unknown?null:sold.filter(p=>p.is_overseas===true).length;
 return {teams,records,sold,unsold,roles,spent:sumMoney(teams.map(t=>t.spent)),remaining:sumMoney(teams.map(t=>t.remaining)),overseas,domestic:overseas===null?null:sold.length-overseas};
}
export function frozenPool(r){return [...arr(r?.teams).flatMap(t=>arr(t.squad).map(p=>({...p,id:p.room_player_id,status:'SOLD',franchise_code:t.franchise_code}))),...arr(r?.unsold_players).map(p=>({...p,id:p.room_player_id,status:'UNSOLD'}))];}
// A local preflight is advisory: the transaction remains the only completion authority.
export function completionCheck({auction:a,room,round,queue,teams,members,squads,master,host,ready,pending}){
 const q=arr(queue),ts=arr(teams),ms=arr(members),ss=arr(squads),players=new Map(q.map(p=>[p.id,p])),meta=new Map(arr(master).map(p=>[p.id,p]));
 const min=room?.min_squad_size??18,max=room?.max_squad_size??25,maxOS=room?.max_overseas_players??8,initial=cents(room?.starting_purse);
 const checks=[
  {name:'Authenticated host and fresh live state',ok:!!(host&&ready&&!pending)},
  {name:'Auction active and idle',ok:!!(a?.status==='ACTIVE'&&room?.status==='IN_PROGRESS'&&['current_player_id','current_bid','current_bidder_team_id','timer_started_at','timer_deadline_at','paused_at'].every(k=>a[k]==null))},
  {name:'Main pool fully settled',ok:q.length===543&&q.every(p=>['SOLD','UNSOLD'].includes(p.status))},
  {name:'Opened mini-round settled',ok:a?.round_type==='MAIN'&&a.current_round_number===1||a?.round_type==='UNSOLD'&&round?.auction_id===a.id&&round?.round_number===a.current_round_number&&round?.phase==='COMPLETED'&&arr(round.queue).every(x=>['SOLD','UNSOLD'].includes(x.outcome))},
  {name:'Every owner has exactly one franchise',ok:ts.length>=4&&ts.length<=10&&ts.length<=Number(room?.max_participants)&&ms.length===ts.length&&ms.every(m=>ts.filter(t=>t.participant_id===m.id).length===1)},
  {name:'Sold players match confirmed squad assignments',ok:ss.every(s=>players.get(s.room_player_id)?.status==='SOLD'&&ts.some(t=>t.id===s.team_id))&&new Set(ss.map(s=>s.room_player_id)).size===ss.length&&q.filter(p=>p.status==='SOLD').every(p=>ss.some(s=>s.room_player_id===p.id))}
 ];
 const rows=ts.map(t=>{const owned=ss.filter(s=>s.team_id===t.id),flags=owned.map(s=>{const p=players.get(s.room_player_id);return meta.get(p?.player_id)?.is_overseas??p?.is_overseas});const overseas=flags.every(v=>typeof v==='boolean')?flags.filter(Boolean).length:null;const spent=sumMoney(owned.map(s=>cents(s.purchase_price))),remaining=cents(t.remaining_purse);const issues=[];if(owned.length<min||owned.length>max)issues.push(`Squad must contain ${min}–${max} players`);if(overseas===null)issues.push('Nationality data unavailable');else if(overseas>maxOS)issues.push(`Maximum ${maxOS} overseas players`);if(initial===null||remaining===null||spent===null||remaining+spent!==initial)issues.push('Purse does not reconcile');return {...t,count:owned.length,overseas,spent,remaining,issues,ok:!issues.length}});
 return {checks,rows,canComplete:checks.every(c=>c.ok)&&rows.length>0&&rows.every(t=>t.ok),min,max,maxOS};
}
export function archiveMatches(room,result,filter={}){
 const query=String(filter.query||'').trim().toLowerCase(),name=String(room?.name||'').toLowerCase();
 if(room?.status!=='COMPLETED'||query&&!name.includes(query))return false;
 if(!result)return filter.franchise||filter.from||filter.to||filter.player||filter.owners||filter.minSpend||filter.maxSpend||filter.minSquad?'unknown':true;
 const ts=arr(result.teams),time=Date.parse(result.completed_at||''),day=Number.isFinite(time)?new Date(time).toISOString().slice(0,10):'';
 if(filter.from&&(!day||day<filter.from)||filter.to&&(!day||day>filter.to)||filter.owners&&ts.length!==Number(filter.owners))return false;
 const candidates=filter.franchise?ts.filter(t=>t.franchise_code===filter.franchise):ts;
 if(!candidates.length)return false;
 const player=String(filter.player||'').trim().toLowerCase();
 return candidates.some(t=>(!player||arr(t.squad).some(p=>String(p.full_name||'').toLowerCase().includes(player)))&&(!filter.minSquad||t.squad_size>=Number(filter.minSquad))&&(!filter.minSpend||cents(t.spent)!==null&&cents(filter.minSpend)!==null&&cents(t.spent)>=cents(filter.minSpend))&&(!filter.maxSpend||cents(t.spent)!==null&&cents(filter.maxSpend)!==null&&cents(t.spent)<=cents(filter.maxSpend)));
}
export function bidBattles(bids,result){const names=new Map(frozenPool(result).map(p=>[p.id,p])),by=new Map();for(const b of arr(bids)){if(!names.has(b.room_player_id)||cents(b.bid_amount)===null)continue;const row=by.get(b.room_player_id)||{player:names.get(b.room_player_id),count:0,teams:new Set(),highest:0};row.count++;row.teams.add(b.team_id);row.highest=Math.max(row.highest,cents(b.bid_amount));by.set(b.room_player_id,row)}return [...by.values()].sort((a,b)=>b.count-a.count||b.teams.size-a.teams.size||b.highest-a.highest);}
