// Presentation helpers. Never contain bot credentials or call private bridge routes.
export function channelURL(value){
 try { const u=new URL(String(value).trim());
  if(u.origin!=="https://discord.com"||u.username||u.password||!/^\/channels\/[0-9]{17,20}\/[0-9]{17,20}\/?$/.test(u.pathname)||u.search||u.hash) return '';
  return u.origin+u.pathname.replace(/\/$/,'');
 }catch{return ''}
}
const norm=v=>String(v??'').normalize('NFKC').trim().replace(/\s+/g,' ').toLowerCase();
const key=(n,c)=>norm(n)+'|'+norm(c);
export function featuredPool(roster,master,queue=[]){
 const map=new Map();for(const r of roster){for(const n of new Set([r.name,r.alias].filter(Boolean))){const k=key(n,r.country);if(map.has(k)&&map.get(k)!==r)map.set(k,null);else map.set(k,r)}}
 const lots=new Map(queue.map(q=>[q.player_id,q]));
 if(master===null)return roster.map(r=>({full_name:r.name,country:r.country,role:r.role,profile_image_url:r.photo,roster_cap:r.cap}));
 const seen=new Set();return master.flatMap(p=>{
  if(p.is_active!==true||!p.id||seen.has(p.id))return [];
  const r=map.get(key(p.full_name,p.country)),q=lots.get(p.id);if(!r&&!q)return [];
  seen.add(p.id);return [{...p,profile_image_url:p.profile_image_url||r?.photo||'',auction_category:q?.auction_category,roster_cap:r?.cap}];
 });
}
export function sampleFeatured(pool,random=Math.random){
 const a=[...pool];for(let i=a.length-1;i>0;i--){const j=Math.floor(random()*(i+1));[a[i],a[j]]=[a[j],a[i]]}return a.slice(0,10);
}
export function connectionRows(teams,participants,fresh){
 return teams.map(t=>{const m=participants.find(p=>p.id===t.participant_id);return {code:t.franchise_code,name:m?.username||t.franchise_name||t.franchise_code,state:!fresh?'Unknown':m?.connection_status==='CONNECTED'?'Connected':m?.connection_status==='DISCONNECTED'?'Disconnected':'Unknown'}});
}
