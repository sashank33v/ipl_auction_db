import test from 'node:test';
import assert from 'node:assert/strict';
import {ownerIdentity} from '../src/lobby.js';
const room={host_user_id:'host'},user={id:'host',username:'HostName'};
test('host and you labels can coexist; real username is preserved',()=>{assert.deepEqual(ownerIdentity({user_id:'host',username:'HostName'},user,room),{username:'HostName',you:true,host:true});});
test('other participant is never labelled host; role comes from IDs',()=>{assert.deepEqual(ownerIdentity({user_id:'other',username:'host'},user,room),{username:'host',you:false,host:false});assert.deepEqual(ownerIdentity({user_id:'host',username:'HostName'},{id:'other',username:'Other'},room),{username:'HostName',you:false,host:true});});
test('only self may fall back to authenticated username; unknown names are explicit',()=>{assert.equal(ownerIdentity({user_id:'host'},user,room).username,'HostName');assert.equal(ownerIdentity({user_id:'other'},user,room).username,'Name unavailable');assert.deepEqual(ownerIdentity(undefined,undefined,undefined),{username:'Name unavailable',you:false,host:false});});
