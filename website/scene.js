/* Each link follows a stadium-shaped centerline. Its tube normals also drive
   the reflected studio lights, so the highlights move with the sculpture. */
(() => {
  const canvas = document.querySelector("canvas");
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  const motion = matchMedia("(prefers-reduced-motion: reduce)");
  const vertices = [], faces = [];
  const around = 96, tube = 36, radius = .64, straight = .78;
  const arc = Math.PI * radius, perimeter = 2 * (straight + arc);
  function link(material, offset, tilt) {
    const start = vertices.length;
    for (let i = 0; i < around; i++) {
      let d = perimeter * i / around, x, y, nx, ny;
      if (d < straight) {
        x = d - straight/2; y = radius; nx = 0; ny = 1;
      } else if ((d -= straight) < arc) {
        const a = Math.PI/2 - d/radius;
        nx = Math.cos(a); ny = Math.sin(a); x = straight/2 + radius*nx; y = radius*ny;
      } else if ((d -= arc) < straight) {
        x = straight/2 - d; y = -radius; nx = 0; ny = -1;
      } else {
        const a = -Math.PI/2 - (d-straight)/radius;
        nx = Math.cos(a); ny = Math.sin(a); x = -straight/2 + radius*nx; y = radius*ny;
      }
      for (let j=0; j<tube; j++) {
        const angle=2*Math.PI*j/tube, a=nx*Math.cos(angle), b=ny*Math.cos(angle), c=Math.sin(angle);
        const by=b*Math.cos(tilt)-c*Math.sin(tilt), bz=b*Math.sin(tilt)+c*Math.cos(tilt);
        vertices.push([x+offset+.235*a,y*Math.cos(tilt)+.235*by,y*Math.sin(tilt)+.235*bz,a,by,bz]);
        const k=(u,v)=>start+(u%around)*tube+(v%tube);
        faces.push({indices:[k(i,j),k(i+1,j),k(i+1,j+1),k(i,j+1)],material});
      }
    }
  }
  link(0,-.76,-.25); link(1,.76,1.13);
  function paint() {
    frame=0;
    const {width:w,height:h}=canvas.getBoundingClientRect();
    if(!w || !h || canvas.getBoundingClientRect().bottom<0) return;
    const pixelRatio=Math.min(devicePixelRatio,1.6);
    if(canvas.width!==Math.round(w*pixelRatio)||canvas.height!==Math.round(h*pixelRatio)){
      canvas.width=Math.round(w*pixelRatio);canvas.height=Math.round(h*pixelRatio);
    }
    ctx.setTransform(pixelRatio,0,0,pixelRatio,0,0);ctx.clearRect(0,0,w,h);
    const t=motion.matches?0:Math.min(1,Math.max(0,scrollY/innerHeight));
    const ax=.67+t*.58, ay=-.32+t*.55, az=.52-t*.32;
    const cx=Math.cos(ax),sx=Math.sin(ax),cy=Math.cos(ay),sy=Math.sin(ay),cz=Math.cos(az),sz=Math.sin(az);
    function rotate(x,y,z){
      const v=y*cx-z*sx,u=y*sx+z*cx,l=x*cy+u*sy;
      return [l*cz-v*sz,l*sz+v*cz,-x*sy+u*cy];
    }
    const scale=Math.min(w*.236,h*.31);
    const points=vertices.map(([x,y,z,a,b,c])=>{
      const [u,v,d]=rotate(x,y,z), n=rotate(a,b,c), perspective=6/(6-d);
      return [w*.50+scale*u*perspective,h*.49-scale*v*perspective,d,...n];
    });
    const visible=[];
    for(const face of faces){
      const p=face.indices.map(i=>points[i]);
      const nx=(p[0][3]+p[2][3])/2, ny=(p[0][4]+p[2][4])/2,nz=(p[0][5]+p[2][5])/2;
      if(nz<-.18) continue;
      const rx=2*nz*nx, ry=2*nz*ny, rz=2*nz*nz-1;
      const band=Math.tanh(4*(ry+.20*rx-.05));
      const light=Math.exp(-Math.pow((ry-.54*rx-.39)*4.3,2));
      const rim=Math.pow(1-Math.max(0,nz),2);
      const energy=.45+.23*band+.19*ry+.10*rz+.19*rim;
      const tint=face.material?[180,177,191]:[115,75,233];
      const add=(face.material?81:104)*light;
      const color=tint.map(channel=>Math.round(Math.max(0,Math.min(255,channel*(energy+.24)+add))));
      visible.push({p,z:p[0][2]+p[2][2],color:"rgb("+color.join(",")+")"});
    }
    visible.sort((a,b)=>a.z-b.z);
    ctx.lineWidth=.7;ctx.lineJoin="round";
    for(const {p,color} of visible){
      ctx.beginPath();ctx.moveTo(p[0][0],p[0][1]);for(let i=1;i<4;i++)ctx.lineTo(p[i][0],p[i][1]);
      ctx.closePath();ctx.fillStyle=ctx.strokeStyle=color;ctx.fill();ctx.stroke();
    }
  }
  let frame=0;
  function schedule(){if(!frame)frame=requestAnimationFrame(paint);}
  new ResizeObserver(schedule).observe(canvas);
  addEventListener("scroll",schedule,{passive:true}); motion.addEventListener("change",schedule);
  if("IntersectionObserver" in window && !motion.matches){
    const observer=new IntersectionObserver(entries=>{
      for(const entry of entries)if(entry.isIntersecting){
        if(!motion.matches)entry.target.animate([{opacity:.25,transform:"translateY(22px)"},{opacity:1,transform:"translateY(0)"}],{duration:560,easing:"cubic-bezier(.2,.8,.2,1)"});
        observer.unobserve(entry.target);
      }
    },{threshold:.2});
    document.querySelectorAll(".steps li,.packages article").forEach(node=>observer.observe(node));
  }
  schedule();
})();
