"use strict";
/* ================= 5. l'essai : la configuration s'écrit ================= */
(function(){
  const code=$('#s5 .code'); if(!code) return;
  const w=ecrire(code), cur=document.createElement('span'); cur.className='cur'; cur.setAttribute('aria-hidden','true');
  let at;
  // the text is written over the first 85 % of the staging; the cursor follows the last character, then blinks on (CSS)
  inner.s5=(t,In,Out,stat)=>{
    w.pose(stat?1:clamp(t/.85));
    if(stat){cur.remove();return;}
    const h=w.tete(); if(h!==at||!cur.isConnected){at=h; h?h.after(cur):code.prepend(cur);}
  };
})();
