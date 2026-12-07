import test from 'node:test';
import assert from 'node:assert/strict';
import {paintPassword,passwordVisibility} from '../src/password-visibility.js';
test('password default hidden, toggles without changing password value, accessible state',()=>{
 const input={type:'password',value:'TestPassword123!'};
 const attrs={};const button={setAttribute(k,v){attrs[k]=v}};
 paintPassword(input,button,false);assert.equal(input.type,'password');assert.equal(attrs['aria-label'],'Show password');assert.equal(attrs['aria-pressed'],'false');
 paintPassword(input,button,true);assert.equal(input.type,'text');assert.equal(input.value,'TestPassword123!');assert.equal(attrs['aria-label'],'Hide password');assert.equal(attrs['aria-pressed'],'true');
 paintPassword(input,button,false);assert.equal(input.type,'password');assert.equal(input.value,'TestPassword123!');
});
test('does not modify other modal forms',()=>{
 for(const kind of ['create','join','budget','quick-custom','experience']){
  passwordVisibility({querySelector(){return {dataset:{form:kind},querySelectorAll(){throw Error('unrelated modal touched')}}}});
 }
 passwordVisibility({querySelector(){return null}});
});
