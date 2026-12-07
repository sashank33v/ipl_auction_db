// F11.6A: only existing authentication modal password inputs are affected.
const eye = '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/></svg>';
const eyeOff = '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m3 3 18 18M10.6 10.6a2 2 0 0 0 2.8 2.8M9.4 5.4A10 10 0 0 1 12 5c6.5 0 10 7 10 7a16 16 0 0 1-2.2 3M6.2 6.2C3.5 8.4 2 12 2 12s3.5 7 10 7a10 10 0 0 0 4.5-1.1"/></svg>';
export function paintPassword(input,button,show){
  input.type=show?'text':'password';
  button.setAttribute('aria-pressed',String(show));
  const title=show?'Hide password':'Show password';
  button.setAttribute('aria-label',title);
  button.title=title;
  button.innerHTML=show?eyeOff:eye;
}
export function passwordVisibility(root){
  const form=root.querySelector('#modalform');
  if(!form||!['login','register','auth-reset','auth-change','auth-link'].includes(form.dataset.form))return;
  for(const input of form.querySelectorAll('input[type="password"]')){
    if(input.closest('.arena-auth-password'))continue;
    const doc=input.ownerDocument;
    const wrap=doc.createElement('span');wrap.className='arena-auth-password';
    const button=doc.createElement('button');button.type='button';button.className='arena-auth-eye';
    // Keep the eye button outside the label, so the label contains only its own input.
    const label=input.closest('label');
    if(label&&!input.id){input.id='arena-auth-'+form.dataset.form+'-'+input.name;label.htmlFor=input.id;}
    const field=label||input;
    field.before(wrap);wrap.append(field);wrap.append(button);
    paintPassword(input,button,false);
    button.addEventListener('click',()=>{
      const start=input.selectionStart,end=input.selectionEnd;
      paintPassword(input,button,input.type==='password');
      // Preserve typed text and keyboard focus on the actual toggle.
      try{if(start!==null&&end!==null)input.setSelectionRange(start,end)}catch{}
    });
  }
}
