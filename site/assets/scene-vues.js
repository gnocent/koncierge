"use strict";
/* ================= 3. treemap, sparklines, heatmap ================= */
(function(){
  const MUTED='#5b6478';
  // ---- treemap: one frame per consumer group (the first one large), one tile per partition of its topic;
  // area = read rate, colour = lag in time
  const tmS=$('#tm'), FW=600, FH=356, GAP=8, BIGW=DATA.parts.length>1?Math.round(FW*.58):FW, frames=[], stg=[];
  // scale A of the product (light theme, 40 steps): green at 0, yellow at 1 min, orange at 5 min, red from 15 min
  const PALA='7fd09b 84d199 88d297 8dd394 91d592 96d690 9bd78e 9fd88c a5d98a acda87 b4dc85 bbdd82 c3de80 cadf7e d1df79 d7dc70 ddda68 e4d75f ead457 f0d14e f3cc49 f3c546 f2be43 f2b740 f2b03d f1a93a f1a137 f19a34 f09332 f08c2f ec822e e7772e e26d2e de622e d9572e d44d2d cf422d ca372d c52d2d c0222d'.split(' ');
  const DSTEPS=[0,60,300,900];
  const delayHex=s=>{if(s>=900)return '#'+PALA[39];if(!(s>0))return '#'+PALA[0];let k=0;while(k<2&&s>=DSTEPS[k+1])k++;
    const pos=(k+(s-DSTEPS[k])/(DSTEPS[k+1]-DSTEPS[k]))/3;return '#'+PALA[Math.min(38,Math.floor(pos*40))];};
  // a tile is a tint of its colour on white, with a solid edge on the left, as in the product
  const tintOf=h=>'#'+[1,3,5].map(i=>Math.round(parseInt(h.slice(i,i+2),16)*.34+255*.66).toString(16).padStart(2,'0')).join('');
  const rgb=c=>`rgb(${c.join()})`;
  const cut=(out,it,x,y,w,h)=>{if(it.length===1){out.push({...it[0],x,y,w,h});return;}
    const tot=it.reduce((s,i)=>s+i.v,0);let acc=it[0].v,k=1;while(k<it.length-1&&acc+it[k].v<=tot/2){acc+=it[k].v;k++;}
    const f=acc/tot;if(w>=h){cut(out,it.slice(0,k),x,y,w*f,h);cut(out,it.slice(k),x+w*f,y,w*(1-f),h);}else{cut(out,it.slice(0,k),x,y,w,h*f);cut(out,it.slice(k),x,y+h*f,w,h*(1-f));}};
  const fit=(s,w,fs)=>{const m=Math.max(1,Math.floor(w/(fs*.52)));return s.length>m?s.slice(0,Math.max(1,m-1))+'…':s;};
  const SP4=[0,1/3,2/3,1];
  if(ETROIT){
    // narrow layout: portrait viewBox 346 wide (1 unit = 1 px on a phone), frames stacked, legend below
    const NW=346, NG=8, GH=[240,150], defs=el('defs',{},tmS), pat=el('pattern',{id:'tm-hatch',width:7,height:7,patternUnits:'userSpaceOnUse',patternTransform:'rotate(45)'},defs);
    el('rect',{width:7,height:7,fill:'#eef0f5'},pat);el('line',{x1:0,y1:0,x2:0,y2:7,stroke:'#9aa3b8','stroke-width':2.2},pat);
    const gr=el('linearGradient',{id:'tm-scale',x1:0,x2:1,y1:0,y2:0},defs);
    PALA.forEach((h,i)=>{if(i%3===0)el('stop',{offset:i/39,'stop-color':'#'+h},gr);});
    const cw=(NW-NG)/2;let ny=0;
    DATA.parts.forEach((P,i)=>{
      const big=i===0, j=i-1, x=big?0:(j%2)*(cw+NG), w=big?NW:cw, h=GH[big?0:1], y=big?0:GH[0]+NG+Math.floor(j/2)*(h+NG), fs=big?13:11, head=big?36:34, dl=L.delayText(P.rate>0?P.lag/P.rate:null);
      el('title',{},tmS,L.frameTitle(P.group,P.topic));
      el('rect',{x,y,width:w,height:h,rx:big?12:8,fill:'#f7f8fb',stroke:'#c9cfdd','stroke-width':1.5},tmS);
      const dw=dl.length*10*.52+6;
      el('text',{x:x+8,y:y+16,'font-size':fs,'font-weight':700,fill:C.ink},tmS,fit(P.group,big?w-24-dw:w-14,fs));
      if(big) el('text',{x:x+w-8,y:y+16,'font-size':10,'text-anchor':'end',fill:MUTED},tmS,dl);
      el('text',{x:x+8,y:y+29,'font-size':10,fill:MUTED},tmS,big?fit(P.topic,w-16,10):dl);
      const out=[];
      if(P.rows.length) cut(out,P.rows.map(r=>({...r,v:Math.max(r.rate,1)})).sort((a,b)=>b.v-a.v),x+4,y+head,w-8,h-head-4);
      out.forEach(t=>{
        const idle=!(t.rate>0)||t.delay==null, c=idle?null:delayHex(t.delay);
        el('rect',{x:t.x+1,y:t.y+1,width:t.w-2,height:t.h-2,rx:3,fill:idle?'url(#tm-hatch)':tintOf(c),stroke:idle?'#9aa3b8':'rgba(23,32,56,.14)','stroke-width':1},tmS);
        if(!idle) el('rect',{x:t.x+1,y:t.y+1,width:3,height:t.h-2,rx:1.5,fill:c},tmS);
        if(t.w>=24&&t.h>=14) el('text',{x:t.x+7,y:t.y+11.5,'font-size':9,'font-weight':700,fill:C.ink},tmS,L.partN(t.p));
      });
      ny=Math.max(ny,y+h);
    });
    // legend: title, colour bar with its four marks, then the hatch key and the area rule
    el('text',{x:0,y:ny+22,'font-size':11,fill:MUTED},tmS,L.colourDelay);
    el('rect',{x:0,y:ny+30,width:NW,height:9,rx:4.5,fill:'url(#tm-scale)'},tmS);
    L.delayStops.forEach((s,i)=>el('text',{x:SP4[i]*NW,y:ny+54,'font-size':10,fill:MUTED,'text-anchor':i?(i<3?'middle':'end'):'start'},tmS,s));
    el('rect',{x:0,y:ny+64,width:12,height:12,rx:2,fill:'url(#tm-hatch)',stroke:'#9aa3b8'},tmS);
    el('text',{x:18,y:ny+74,'font-size':11,fill:MUTED},tmS,L.noFlow);
    el('text',{x:NW,y:ny+74,'font-size':11,'text-anchor':'end',fill:MUTED},tmS,L.areaRead);
    tmS.setAttribute('viewBox',`0 0 ${NW} ${ny+84}`);
  }else{
  // frames: the first group on the left, the others share a grid on the right
  const rest=DATA.parts.length-1, cols=rest>2?2:1, nrow=Math.ceil(rest/cols), RX=BIGW+GAP, RW=FW-RX;
  DATA.parts.forEach((P,i)=>{
    const cw=(RW-GAP*(cols-1))/cols, ch=(FH-GAP*(nrow-1))/nrow, j=i-1;
    frames.push(i?{P,big:false,x:RX+(j%cols)*(cw+GAP),y:Math.floor(j/cols)*(ch+GAP),w:cw,h:ch}:{P,big:true,x:0,y:0,w:BIGW,h:FH});
  });
  const defs=el('defs',{},tmS), pat=el('pattern',{id:'tm-hatch',width:7,height:7,patternUnits:'userSpaceOnUse',patternTransform:'rotate(45)'},defs);
  el('rect',{width:7,height:7,fill:'#eef0f5'},pat);el('line',{x1:0,y1:0,x2:0,y2:7,stroke:'#9aa3b8','stroke-width':2.2},pat);
  const gr=el('linearGradient',{id:'tm-scale',x1:0,x2:1,y1:0,y2:0},defs);
  const SP=[0,1/3,2/3,1];PALA.forEach((h,i)=>{if(i%3===0)el('stop',{offset:i/39,'stop-color':'#'+h},gr);});
  const total=DATA.parts.reduce((s,P)=>s+P.rows.length,0), V=[[-800,-340,-90],[700,-560,120],[950,140,-60],[-560,640,180],[0,-860,45],[860,540,-120],[-950,120,75],[320,860,-45],[-340,-760,160],[760,-240,-170]];
  const fly=(i,n)=>{const v=V[i%V.length];
    return el('g',{'data-d':Math.min(.4,i/n*.4).toFixed(3),'data-out':`${-v[1]},${v[0]},${-v[2]},.4`},tmS);};
  // staging by t: frames then tiles, each a child group that fades in and grows from its centre
  const nF=frames.length, mk=(par,cx,cy,a,d,k0)=>{const g=el('g',{},par);g.style.transformOrigin=`${cx}px ${cy}px`;stg.push({g,a,d,k0});return g;};
  let ti=0;
  frames.forEach((F,fi)=>{
    const {P,big,x,y,w,h}=F, fs=big?13:10.5, head=big?38:32, dl=L.delayText(P.rate>0?P.lag/P.rate:null);
    // many tiles: the small frames fly in as one piece each
    // the frame and its header have their own entry and exit, under the tiles
    const whole=!big&&total>120, FV=[[-420,-160,-8],[260,-420,10],[520,-120,-12],[300,360,9],[560,280,-10]][fi%5];
    const host=whole?fly(fi,frames.length):el('g',{'data-d':(fi*.05).toFixed(2),'data-out':`${-FV[0]},${-FV[1]},${-FV[2]},.8`},tmS);
    const fg=mk(host,x+w/2,y+h/2,fi/nF*.13,.12,.9);
    el('title',{},fg,L.frameTitle(P.group,P.topic));
    el('rect',{x,y,width:w,height:h,rx:big?12:8,fill:'#f7f8fb',stroke:'#c9cfdd','stroke-width':1.5},fg);
    const dw=dl.length*fs*.52+6;
    // small frames: the whole first line for the name of the group, its delay under it
    el('text',{x:x+10,y:y+(big?20:15),'font-size':fs,'font-weight':700,fill:C.ink},fg,fit(P.group,big?w-24-dw:w-16,fs));
    if(big) el('text',{x:x+w-10,y:y+20,'font-size':fs-1,'text-anchor':'end',fill:MUTED},fg,dl);
    el('text',{x:x+10,y:y+(big?34:27),'font-size':big?10.5:9.5,fill:MUTED},fg,big?fit(P.topic,w-20,10.5):dl);
    const out=[];
    if(P.rows.length) cut(out,P.rows.map(r=>({...r,v:Math.max(r.rate,1)})).sort((a,b)=>b.v-a.v),x+5,y+head,w-10,h-head-5);
    out.forEach((t,kk)=>{
      const idle=!(t.rate>0)||t.delay==null, c=idle?null:delayHex(t.delay), g=mk(whole?host:fly(ti++,total),t.x+t.w/2,t.y+t.h/2,.04+fi/nF*.11+kk/out.length*.16,.09,.8);
      el('rect',{x:t.x+1,y:t.y+1,width:t.w-2,height:t.h-2,rx:3,fill:idle?'url(#tm-hatch)':tintOf(c),stroke:idle?'#9aa3b8':'rgba(23,32,56,.14)','stroke-width':1},g);
      if(!idle) el('rect',{x:t.x+1,y:t.y+1,width:big?4:3,height:t.h-2,rx:1.5,fill:c},g);
      const ink=C.ink;
      if(t.w>=(big?28:24)&&t.h>=(big?17:15)) el('text',{x:t.x+8,y:t.y+(big?15:13),'font-size':big?11:10,'font-weight':700,fill:ink},g,L.partN(t.p));
      if(big&&t.w>=62&&t.h>=33) el('text',{x:t.x+8,y:t.y+28,'font-size':10.5,fill:ink},g,idle?L.noFlow:L.tileRate(fr(t.rate,0)));
    });
  });
  // colour scale, legend
  const tlg=el('g',{'data-in':'0,160,0,1','data-d':'.3','data-out':'-300,200,-6,1'},tmS);
  el('text',{x:0,y:377,'font-size':11.5,fill:MUTED},tlg,L.colourDelay);
  el('rect',{x:0,y:383,width:340,height:9,rx:4.5,fill:'url(#tm-scale)'},tlg);
  L.delayStops.forEach((s,i)=>el('text',{x:SP[i]*340,y:406,'font-size':11,fill:MUTED,'text-anchor':i?(i<3?'middle':'end'):'start'},tlg,s));
  el('rect',{x:372,y:381,width:12,height:12,rx:2,fill:'url(#tm-hatch)',stroke:'#9aa3b8'},tlg);
  el('text',{x:390,y:392,'font-size':11.5,fill:MUTED},tlg,L.noFlow);
  el('text',{x:FW,y:392,'font-size':11.5,'text-anchor':'end',fill:MUTED},tlg,L.areaRead);

  }
  // ---- heatmap: brokers x time, divergent palette around the median
  const hm=$('#hm'), H=DATA.heat, rows=H.rows, n=rows[0].cells.length, med=H.median||1, hrs=Math.round(n*H.step/3600);
  const x0=84, x1=700, cw=(x1-x0)/n, ch=15, VX=792;
  const PAL=[[-.5,[47,95,207]],[-.2,[156,195,232]],[0,[228,242,220]],[.25,[245,226,122]],[.5,[240,160,48]],[1,[168,28,28]]];
  const heat=v=>{const r=clamp((v-med)/med,-.5,1);let k=0;while(k<PAL.length-2&&r>PAL[k+1][0])k++;
    const [a,ca]=PAL[k],[b,cb]=PAL[k+1];return rgb(ca.map((c,i)=>Math.round(lerp(c,cb[i],(r-a)/(b-a)))));};
  const colsG=[];
  if(ETROIT){
    // narrow layout: 346 wide, one text line per broker (name left, current value right) above its row of cells
    const NW=346, RH=13;let y=0;
    rows.forEach((r,j)=>{
      if(!j||rows[j-1].rack!==r.rack){if(j)y+=8;el('text',{x:0,y:y+11,'font-size':11,'font-weight':700,fill:C.ink},hm,L.rackN(r.rack));y+=19;}
      el('text',{x:0,y:y+9,'font-size':10,fill:MUTED},hm,L.brokerN(r.id));
      el('text',{x:NW,y:y+9,'font-size':10,'text-anchor':'end',fill:C.ink},hm,L.msgPerS(r.cells[n-1]));y+=13;
      const g=el('g',{class:'tb'},hm);colsG.push(g);
      for(let i=0;i<n;i++)el('rect',{x:i*NW/n,y,width:NW/n+.2,height:RH,fill:heat(r.cells[i])},g);
      y+=RH+4;
    });
    [[0,L.hoursAgo(hrs),'start'],[NW/2,L.hoursAgo(hrs/2),'middle'],[NW,L.now,'end']].forEach(([x,s,a])=>el('text',{x,y:y+11,'font-size':10,'text-anchor':a,fill:MUTED},hm,s));
    y+=30;
    // legend under the drawing: horizontal palette, left = -50 %, right = +100 %
    const lg=el('linearGradient',{id:'hm-scale',x1:0,x2:1,y1:0,y2:0},el('defs',{},hm));
    PAL.forEach(([r,c])=>lg.appendChild(el('stop',{offset:(r+.5)/1.5,'stop-color':rgb(c)})));
    L.heatLegendTitle.forEach((s,i)=>el('text',{x:0,y:y+i*13,'font-size':10,'font-weight':700,fill:C.ink},hm,s));
    y+=22;el('rect',{x:0,y,width:NW,height:11,rx:3,fill:'url(#hm-scale)'},hm);
    [[-.5,L.minus50,'start'],[0,L.medianLegend(fr(med,0)),'middle'],[.5,L.plus50,'middle'],[1,L.plus100,'end']].forEach(([r,s,a])=>{
      const xx=(r+.5)/1.5*NW;s.forEach((l,i)=>el('text',{x:a==='middle'&&r===.5?xx-8:xx,y:y+25+(r===0?14:0)+i*12,'font-size':10,fill:MUTED,'text-anchor':a},hm,l));});
    hm.setAttribute('viewBox',`0 0 ${NW} ${y+74}`);
  }else{
  const ys=[];let y=4,prev=null;
  rows.forEach(r=>{if(prev!==r.rack){if(prev!==null)y+=5;el('text',{x:0,y:y+10,'font-size':10.5,'font-weight':700,fill:MUTED},hm,L.rackN(r.rack));y+=14;}prev=r.rack;ys.push(y);
    el('text',{x:x0-6,y:y+11,'font-size':10.5,'text-anchor':'end',fill:MUTED},hm,L.brokerN(r.id));
    el('text',{x:VX,y:y+11,'font-size':10.5,'text-anchor':'end',fill:C.ink},hm,L.msgPerS(r.cells[n-1]));y+=ch;});
  for(let i=0;i<n;i++){const g=el('g',{class:'tb'},hm);colsG.push(g);rows.forEach((r,j)=>el('rect',{x:x0+i*cw,y:ys[j],width:cw-.6,height:ch-.8,fill:heat(r.cells[i])},g));}
  [[0,L.hoursAgo(hrs),'start'],[x1-x0,L.now,'end']].forEach(([dx,s,a])=>el('text',{x:x0+dx,y:y+16,'font-size':10.5,'text-anchor':a,fill:MUTED},hm,s));
  el('text',{x:x0+(x1-x0)/2,y:y+16,'font-size':10.5,'text-anchor':'middle',fill:MUTED},hm,L.hoursAgo(hrs/2));
  // legend: vertical palette, top = +100 %
  const lg=el('linearGradient',{id:'hm-scale',x1:0,x2:0,y1:0,y2:1},el('defs',{},hm)), LX=840, LT=40, LH=150;
  [...PAL].reverse().forEach(([r,c])=>el('stop',{offset:(1-r)/1.5,'stop-color':rgb(c)},lg));
  L.heatLegendTitle.forEach((s,i)=>el('text',{x:LX,y:12+i*13,'font-size':10.5,'font-weight':700,fill:C.ink},hm,s));
  el('rect',{x:LX,y:LT,width:11,height:LH,fill:'url(#hm-scale)'},hm);
  [[1,L.plus100],[.5,L.plus50],[0,L.medianLegend(fr(med,0))],[-.5,L.minus50]].forEach(([r,s])=>{
    const yy=LT+(1-r)/1.5*LH;s.forEach((l,i)=>el('text',{x:LX+18,y:yy+4+i*12,'font-size':10.5,fill:MUTED},hm,l));});

  }

  // ---- sparklines: the four brokers with the highest current rate
  const sp=$('#sp'), top4=[...rows].sort((a,b)=>b.cells[n-1]-a.cells[n-1]).slice(0,4), curves=[], heads=[];
  el('rect',{x:0,y:0,width:400,height:400,rx:20,fill:'#fff',stroke:'#d9deea','stroke-width':1.5},sp);
  top4.forEach((r,k)=>{const yy=22+k*94,mn=Math.min(...r.cells),mx=Math.max(...r.cells),last=r.cells[n-1];
    const hd=el('g',{},sp);heads.push(hd);
    el('text',{class:'colh',x:24,y:yy+14},hd,L.sparkHead(r.id,r.rack));
    const t=el('text',{x:24,y:yy+52,'font-size':30,'font-weight':700,fill:C.ink,'letter-spacing':'-1'},hd,fr(last,0));
    el('tspan',{'font-size':13,'font-weight':600,fill:MUTED,dx:6,'letter-spacing':'0'},t,L.msgUnit);
    const d=r.cells.map((v,i)=>`${i?'L':'M'}${(190+i*190/(n-1)).toFixed(1)} ${(yy+62-(v-mn)/(mx-mn||1)*46).toFixed(1)}`).join('');
    curves.push(el('path',{d,fill:'none',stroke:C.accent,'stroke-width':2.2,'stroke-linejoin':'round','stroke-linecap':'round',pathLength:1,'stroke-dasharray':1},sp));
    if(k<3) el('path',{d:`M24 ${yy+82}H376`,stroke:'#e3e7f1'},hd);
  });
  inner.s3=(t,In,Out,stat)=>{
    // heatmap: no coloured cell before the treemap and the curves are done; columns sweep from t=.65 to .97
    const w=stat?2:clamp((t-.65)/.32)*1.12;
    colsG.forEach((g,i)=>{const o=clamp((w-i/colsG.length)*9)*(1-clamp(Out*2));g.style.opacity=o;g.style.transform=`translateY(${(1-o)*(i%2?34:-34)}px)`;});
    // sparklines: block k from .15 to .62, header and figure first, then the curve is drawn
    curves.forEach((c,k)=>{const b=.15+k*.11, h=stat?1:eo(clamp((t-b)/.05)), d=stat?1:eio(clamp((t-b-.03)/.11));
      heads[k].style.opacity=h;c.style.strokeDashoffset=1-d;});
    stg.forEach(m=>{const p=stat?1:eo(clamp((t-m.a)/m.d));m.g.style.opacity=p;m.g.style.transform=`scale(${lerp(m.k0,1,p)})`;});
  };
})();
