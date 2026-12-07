import {FRANCHISES} from './config.js';
export function lobbyReadiness(room,user,members=[],teams=[],queue=[]){
 const ids=new Set(members.map(m=>m.id)),assigned=new Set(teams.filter(t=>ids.has(t.participant_id)&&Object.hasOwn(FRANCHISES,t.franchise_code)).map(t=>t.participant_id));
 const host=!!user?.id&&user.id===room?.host_user_id,prepared=queue.length===543&&new Set(queue.map(p=>p.id||p.room_player_id)).size===543;
 let reason='Ready to start.';
 if(room?.status!=='WAITING')reason='Room is not waiting.';
 else if(!host)reason='Waiting for the room host.';
 else if(members.length<4||members.length>Number(room.max_participants))reason='At least four owners within room capacity are required.';
 else if(!members.some(m=>m.user_id===user.id))reason='The host must join the room.';
 else if(assigned.size!==members.length||teams.length!==members.length||new Set(teams.map(t=>t.franchise_code)).size!==teams.length)reason='Every owner must select a different franchise.';
 const canStart=reason==='Ready to start.';
 if(canStart&&!prepared)reason='Ready: Start will prepare the 543-player queue automatically.';
 return {canStart,prepared,reason,assigned:assigned.size,members:members.length};
}
export function franchiseChangeBody(team,code){if(!team?.id||!Object.hasOwn(FRANCHISES,team.franchise_code)||(code!==''&&!Object.hasOwn(FRANCHISES,code)))throw Error('Invalid franchise selection.');return {expected_team_id:team.id,expected_franchise_code:team.franchise_code,franchise_code:code};}

// Display identity only: authorization and franchise ownership remain server-derived.
export function ownerIdentity(member,user,room){
 const you=!!member?.user_id&&member.user_id===user?.id;
 const host=!!member?.user_id&&member.user_id===room?.host_user_id;
 const username=(typeof member?.username==='string'&&member.username.trim())||(you&&typeof user?.username==='string'&&user.username.trim())||'Name unavailable';
 return {username,you,host};
}
