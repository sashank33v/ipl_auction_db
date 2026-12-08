// Only fixed Google authorization endpoint and locally recognized return fragments.
export function googleAuthorizeURL(raw){
  try{const u=new URL(raw);return u.origin==='https://accounts.google.com'&&u.pathname==='/o/oauth2/v2/auth'&&!u.username&&!u.password&&!u.hash&&u.searchParams.get('response_type')==='code'?u.href:''}catch{return ''}
}
const results=new Set(['success','linked','username','failed','existing','conflict','verify-email']);
export function authReturn(fragment){
  const hash=String(fragment||'');
  if(hash.startsWith('#arena-reset=')){
    const token=hash.slice(13);return {kind:'reset',token:/^[0-9a-f]{64}$/.test(token)?token:''};
  }
  if(hash.startsWith('#arena-google=')){
    const value=hash.slice(14);return {kind:'google',value:results.has(value)?value:'failed'};
  }
  return null;
}
export function matchingPassword(password,confirm){
  const n=new TextEncoder().encode(password||'').length;
  return n>=8&&n<=72&&password===confirm;
}

// Presentation only: the server independently authorizes every admin request.
export const canOpenAdminDashboard=user=>user?.is_admin===true;

// Same 1–50 Unicode-code-point limit as the server, with control characters rejected.
export function usernameChangeBody(value){
 const username=typeof value==='string'?value.trim():'';
 if(!username||[...username].length>50||/\p{Cc}/u.test(username))throw Error('Enter a username of 1–50 characters without control characters.');
 return {username};
}
