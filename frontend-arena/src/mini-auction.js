const miniList=v=>Array.isArray(v)?v:[];
export const NOMINATION_LIMIT=6;
export function miniState({auction,round,queue,teamId,host,ready,pending=false,roomStatus}){
 const q=miniList(queue), a=auction||{}, r=round?.auction_id===a.id&&Number(round.round_number)===Number(a.current_round_number)?round:null;
 const phase=r?.phase||null;
 const idle=!a.current_player_id&&a.current_bid==null&&a.current_bidder_team_id==null&&a.timer_started_at==null&&a.timer_deadline_at==null&&a.paused_at==null;
 const enabled=!!(ready&&!pending&&a.status==='ACTIVE'&&roomStatus==='IN_PROGRESS'&&idle);
 const unsold=q.filter(p=>p.status==='UNSOLD');
 const settled=q.length===543&&q.every(p=>['SOLD','UNSOLD'].includes(p.status));
 const nominations=miniList(r?.nominations), own=new Set(nominations.filter(n=>n.team_id===teamId).map(n=>n.room_player_id));
 const pool=miniList(r?.pool), actualQueue=[...miniList(r?.queue)].sort((a,b)=>a.position-b.position);
 const canOpen=!!(host&&enabled&&settled&&unsold.length&&(a.round_type==='MAIN'||a.round_type==='UNSOLD'&&phase==='COMPLETED'));
 const canNominate=!!(enabled&&teamId&&phase==='NOMINATING'&&a.round_type==='UNSOLD'&&own.size<NOMINATION_LIMIT);
 const canLock=!!(host&&enabled&&phase==='NOMINATING'&&a.round_type==='UNSOLD');
 const canStart=!!(host&&enabled&&phase==='LOCKED'&&a.round_type==='UNSOLD');
 return {phase,unsold,settled,own,pool,actualQueue,nominations,canOpen,canNominate,canLock,canStart,showWorkspace:!!(phase&&phase!=='RUNNING'||canOpen||phase!=='RUNNING'&&settled&&idle&&a.status==='ACTIVE')};
}
export function nominationAllowed(state,id){return !!(state.canNominate&&state.unsold.some(p=>p.id===id)&&!state.own.has(id))}
export function miniCommand(state,action,id){
 if(action==='nominate'&&nominationAllowed(state,id))return {path:'nominate',body:{room_player_id:id}};
 if(action==='open'&&state.canOpen)return {path:'open',body:{}};
 if(action==='lock'&&state.canLock)return {path:'lock',body:{}};
 if(action==='start'&&state.canStart)return {path:'start',body:{}};
 throw new Error('Action unavailable. Review the latest server state.');
}
