"use strict";
/* ================= volume : solides convexes à facettes en SVG, sans dépendance ================= */
// volume(g,{v:[[x,y,z]…],f:[[i…]…],b:[indices des faces « bases »]},{cx,cy,r,sombre,clair,[sombreB,clairB pour les bases],arete,aw,[d: distance de l'oeil, 4 par défaut]}) : un <polygon> par face (sommets ordonnés dans le sens direct vu
// de l'extérieur), y vers le bas, z vers l'observateur. pose(rx,ry,rz) tourne, projette en légère perspective, masque les faces
// arrière (convexe : pas de tri) et ombre à plat chaque face (lumière fixe en haut à gauche) entre sombre et clair.
const volume=(g,s,o)=>{
  const hx=c=>[1,3,5].map(i=>parseInt(c.slice(i,i+2),16)), A=hx(o.sombre), B=hx(o.clair), A2=hx(o.sombreB||o.sombre), B2=hx(o.clairB||o.clair), D=o.d||4, nv=s.v.length;
  const X=new Float64Array(nv), Y=new Float64Array(nv), Z=new Float64Array(nv), PX=new Float64Array(nv), PY=new Float64Array(nv);
  const LX=-.45, LY=-.6, LZ=.66, ll=Math.hypot(LX,LY,LZ), lx=LX/ll, ly=LY/ll, lz=LZ/ll;
  // normale unitaire et distance au centre de chaque face (méthode de Newell, robuste aux faces non planes)
  const fa=s.f.map((f,fi)=>{let nx=0,ny=0,nz=0;f.forEach((a,k)=>{const p=s.v[a],q=s.v[f[(k+1)%f.length]];nx+=(p[1]-q[1])*(p[2]+q[2]);ny+=(p[2]-q[2])*(p[0]+q[0]);nz+=(p[0]-q[0])*(p[1]+q[1]);});
    const m=Math.hypot(nx,ny,nz);nx/=m;ny/=m;nz/=m;const c=f.reduce((t,a)=>t+s.v[a][0]*nx+s.v[a][1]*ny+s.v[a][2]*nz,0)/f.length;
    return {f,nx,ny,nz,h:c,e:el('polygon',{fill:o.sombre,stroke:o.arete,'stroke-width':o.aw||.7,'stroke-linejoin':'round'},g),pts:'',fill:'',vis:true,A:s.b&&s.b.includes(fi)?A2:A,B:s.b&&s.b.includes(fi)?B2:B};});
  const pose=(rx,ry,rz)=>{
    const a=Math.cos(rx),b=Math.sin(rx),c=Math.cos(ry),d=Math.sin(ry),e=Math.cos(rz),f=Math.sin(rz);
    // M = Rz Ry Rx
    const m00=e*c, m01=e*d*b-f*a, m02=e*d*a+f*b, m10=f*c, m11=f*d*b+e*a, m12=f*d*a-e*b, m20=-d, m21=c*b, m22=c*a;
    for(let i=0;i<nv;i++){const p=s.v[i],x=p[0],y=p[1],z=p[2];X[i]=m00*x+m01*y+m02*z;Y[i]=m10*x+m11*y+m12*z;Z[i]=m20*x+m21*y+m22*z;
      const k=D/(D-Z[i]);PX[i]=o.cx+X[i]*k*o.r;PY[i]=o.cy+Y[i]*k*o.r;}
    for(const q of fa){
      const nx=m00*q.nx+m01*q.ny+m02*q.nz, ny=m10*q.nx+m11*q.ny+m12*q.nz, nz=m20*q.nx+m21*q.ny+m22*q.nz;
      const vis=D*nz-q.h>0;
      if(vis!==q.vis){q.vis=vis;q.e.setAttribute('display',vis?'':'none');}
      if(!vis)continue;
      let pts='';for(let k=0;k<q.f.length;k++){const i=q.f[k];pts+=(k?' ':'')+PX[i].toFixed(1)+','+PY[i].toFixed(1);}
      if(pts!==q.pts){q.pts=pts;q.e.setAttribute('points',pts);}
      const t=clamp(nx*lx+ny*ly+nz*lz+.05), col='#'+[0,1,2].map(i=>Math.round(q.A[i]+(q.B[i]-q.A[i])*t).toString(16).padStart(2,'0')).join('');
      if(col!==q.fill){q.fill=col;q.e.setAttribute('fill',col);}
    }};
  return {pose};
};
// polyedre(N) : solide convexe dont chaque face est tangente à la sphère unité dans une direction de N (intersection de demi-espaces),
// ramené au rayon 1 ; chaque face part d'un grand carré de son plan, rogné par les plans des autres faces.
const polyedre=N=>{
  const unit=p=>{const l=Math.hypot(...p);return p.map(x=>x/l);}, dot=(a,b)=>a[0]*b[0]+a[1]*b[1]+a[2]*b[2], cross=(a,b)=>[a[1]*b[2]-a[2]*b[1],a[2]*b[0]-a[0]*b[2],a[0]*b[1]-a[1]*b[0]];
  N=N.map(unit); const v=[], f=[], id=p=>{let i=v.findIndex(q=>Math.hypot(q[0]-p[0],q[1]-p[1],q[2]-p[2])<1e-6);if(i<0){i=v.length;v.push(p);}return i;};
  N.forEach((n,i)=>{const u=unit(cross(n,Math.abs(n[0])<.9?[1,0,0]:[0,1,0])), w=cross(n,u);
    let P=[[9,9],[-9,9],[-9,-9],[9,-9]].map(([a,b])=>n.map((x,k)=>x+a*u[k]+b*w[k]));
    N.forEach((m,j)=>{if(j===i||!P.length)return;const Q=[];
      P.forEach((p,k)=>{const q=P[(k+1)%P.length], dp=dot(p,m)-1, dq=dot(q,m)-1;if(dp<=1e-9)Q.push(p);
        if((dp<-1e-9&&dq>1e-9)||(dp>1e-9&&dq<-1e-9)){const t=dp/(dp-dq);Q.push(p.map((x,k)=>x+t*(q[k]-x)));}});P=Q;});
    const ids=[];P.forEach(p=>{const k=id(p);if(!ids.includes(k))ids.push(k);});if(ids.length>2)f.push(ids);});
  const r=Math.max(...v.map(p=>Math.hypot(...p)));return {v:v.map(p=>p.map(x=>x/r)),f};
};
// cerfsVolants() : les 60 directions des faces de l'hexécontaèdre deltoïdal (60 cerfs-volants égaux) : pour chaque face de l'icosaèdre
// (arête 2) et chacun de ses sommets, le sommet poussé le long de la normale de la face (sommets du rhombicosidodécaèdre)
const cerfsVolants=()=>{
  const g=(1+Math.sqrt(5))/2, V=[], N=[], d=1/Math.sin(Math.acos(Math.sqrt(5)/3)/2), near=(a,b)=>Math.abs(Math.hypot(a[0]-b[0],a[1]-b[1],a[2]-b[2])-2)<1e-6;
  for(const a of[-1,1])for(const b of[-g,g])V.push([0,a,b],[a,b,0],[b,0,a]);
  for(let i=0;i<12;i++)for(let j=i+1;j<12;j++)for(let k=j+1;k<12;k++)if(near(V[i],V[j])&&near(V[i],V[k])&&near(V[j],V[k])){
    const c=[0,1,2].map(q=>V[i][q]+V[j][q]+V[k][q]), l=Math.hypot(...c);[i,j,k].forEach(m=>N.push(V[m].map((x,q)=>x+d*c[q]/l)));}
  return N;
};
// prisme régulier à n côtés couché sur l'axe x (longueur len, rayon rad, en unités du modèle) ; faces 0..n-1 : côtés, n et n+1 : bases.
// Les côtés sont centrés à 0, 360/n, … degrés dans le plan (y,z) : à rx=90° la face 0 regarde l'observateur.
const prisme=(n,len,rad)=>{
  const h=len/2, v=[], f=[], a=i=>(i-.5)*2*Math.PI/n;
  for(let i=0;i<n;i++)v.push([-h,rad*Math.cos(a(i)),rad*Math.sin(a(i))]);
  for(let i=0;i<n;i++)v.push([h,rad*Math.cos(a(i)),rad*Math.sin(a(i))]);
  for(let i=0;i<n;i++){const j=(i+1)%n;f.push([i,j,n+j,n+i]);}
  f.push([...Array(n)].map((_,i)=>n-1-i),[...Array(n)].map((_,i)=>n+i));
  return {v,f,b:[n,n+1]};
};
