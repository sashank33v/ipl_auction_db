import {cents,decimal} from './api.js';
// A draft belongs to exactly one auction, connection generation and round/lot.
export function bidScope(auction,lot,generation){return auction?.id&&lot?.id?JSON.stringify([auction.id,generation,auction.current_round_number,lot.id]):''}
export function bidBounds(minimum,purse,opening){const min=cents(minimum),cap=cents(purse);if(min===null||cap===null||min<=0||min>cap)return null;return {min,max:opening?min:cap,opening:!!opening}}
export function bidAmount(value,bounds){const n=cents(String(value).trim());return bounds&&n!==null&&n>=bounds.min&&n<=bounds.max?decimal(n):null}
export function sliderValue(value,bounds){if(!bounds)return 0;return Math.min(bounds.max,Math.max(bounds.min,cents(String(value).trim())??bounds.min))}
// Quick raise amounts are based on the authoritative current minimum, not a stale draft.
export function quickRaises(b){return !b||b.opening?[]:[25,50,100,200].map(delta=>({delta,amount:b.min+delta})).filter(x=>x.amount<=b.max)}
