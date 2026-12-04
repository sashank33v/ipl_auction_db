import test from 'node:test';
import assert from 'node:assert/strict';
import {stagePhotoSource} from '../src/stage-photo.js';
test('live hero uses new full-frame copies, never legacy cutouts',()=>{
 assert.equal(stagePhotoSource('http://localhost:8888/assets/players/prithvi-shaw.webp'),'assets/portraits/stage-full-v2/prithvi-shaw.webp');
});
test('fallback and non-player paths are not rewritten',()=>{
 for(const url of ['assets/default-avatar.webp','http://localhost:8888/assets/players/default-avatar.webp','http://localhost:8888/other/photo.webp','http://localhost:8888/assets/players/invalid_name.webp']) assert.equal(stagePhotoSource(url),url);
});
