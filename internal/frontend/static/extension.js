"use strict";
(() => {
  const profile = document.querySelector('.page-content.user.profile');
  const avatar = profile?.querySelector('#profile-avatar-card');
  const parts = location.pathname.split('/').filter(Boolean);
  const tab = new URLSearchParams(location.search).get('tab');
  if (!avatar || parts.length !== 1 || (tab && !['overview', 'repositories'].includes(tab))) return;
  let login;
  try { login = decodeURIComponent(parts[0]); } catch { return; }
  if (!login || /[/\\]/.test(login)) return;
  const bio = profile.querySelector('#readme_profile');
  const menu = profile.querySelector('overflow-menu.ui.menu, .ui.secondary.pointing.menu');
  if (!bio && !menu) return;
  const currentScript = document.currentScript;
  const base = currentScript?.src ? new URL('.', currentScript.src) : new URL('/assets/gitea-plus/', location.origin);
  const nf = new Intl.NumberFormat();
  const fmt = n => nf.format(n);
  const month = new Intl.DateTimeFormat('en', {month:'short', timeZone:'UTC'});
  const parse = value => new Date(`${value}T00:00:00Z`);
  const number = n => Number.isFinite(n) && n >= 0 ? n : 0;
  const colors = {'C++':'#f34b7d', C:'#888888', Go:'#00add8', Rust:'#dea584', Python:'#3572a5', HTML:'#e34c26', JavaScript:'#f1e05a', TypeScript:'#3178c6', CSS:'#563d7c', Lua:'#7070dd', Roff:'#ecdebe', Nix:'#7e7eff', Shell:'#89e051', Java:'#b07219', Ruby:'#701516', Makefile:'#427819', CMake:'#da3434', Other:'#64748b'};
  const palette = ['#7d9fbe','#b789c4','#56b4a9','#dfaa65','#8eaa6d','#d17891','#9fa9d6'];
  function color(name) {
    if (Object.hasOwn(colors, name)) return colors[name];
    let hash=0; for (const c of name) hash=(hash*31+c.codePointAt(0))>>>0;
    return palette[hash%palette.length];
  }
  function el(tag, cls, text) {
    const e=document.createElement(tag); if(cls)e.className=cls; if(text!==undefined)e.textContent=text; return e;
  }
  function svg(tag, attrs={}) {
    const e=document.createElementNS('http://www.w3.org/2000/svg',tag);
    for(const [k,v] of Object.entries(attrs)) e.setAttribute(k,String(v)); return e;
  }
  function section(root,label,meta,partial=false) {
    const s=el('section','gp-section'); const header=el('div','gp-heading');
    header.append(el('h2','',label)); const right=el('div','gp-heading-meta');
    if(meta)right.append(el('span','',meta));
    if(partial){const note=el('span','gp-partial','Partial'); note.title='Some data could not be collected.';right.append(note);}
    header.append(right);s.append(header);root.append(s);return s;
  }
  function blank(s,text){s.append(el('p','gp-empty',text));}
  function addTitle(e,text){const title=svg('title');title.textContent=text;e.append(title);}
  function scrollChart(s,chart){const wrap=el('div','gp-chart-scroll');wrap.append(chart);s.append(wrap);}
  function renderCalendar(root,data){
    const d=data.calendar;if(!d)return;
    const days=Array.isArray(d.days)?d.days:[];
    const s=section(root,'Contribution activity',`${fmt(number(d.total))} commits · last 365 days`,d.status==='partial');
    if(d.status==='unavailable'||!days.length){blank(s,'Contribution data unavailable.');return;}
    const start=parse(days[0].date);if(!Number.isFinite(start.getTime()))return;
    const pad=(start.getUTCDay()+6)%7, cols=Math.ceil((pad+days.length)/7), step=13, left=28, top=19, w=left+cols*step;
    const chart=svg('svg',{viewBox:`0 0 ${w} 113`,role:'img','aria-label':`${fmt(number(d.total))} public commits in the last 365 UTC days`});chart.classList.add('gp-calendar-chart');
    for(const [i,label] of [[0,'Mon'],[2,'Wed'],[4,'Fri']]){const t=svg('text',{x:0,y:top+i*step+8,class:'gp-axis'});t.textContent=label;chart.append(t);}
    let previousMonth=-1,lastLabelCol=-10;
    days.forEach((day,i)=>{
      const date=parse(day.date);if(!Number.isFinite(date.getTime()))return;
      const col=Math.floor((i+pad)/7),row=(i+pad)%7,count=number(day.count);
      if(date.getUTCMonth()!==previousMonth){previousMonth=date.getUTCMonth();if(col-lastLabelCol>=3&&col<=cols-3){const t=svg('text',{x:left+col*step,y:11,class:'gp-axis'});t.textContent=month.format(date);chart.append(t);lastLabelCol=col;}}
      const level=count>=8?4:count>=4?3:count>=2?2:count>=1?1:0;
      const cell=svg('rect',{x:left+col*step,y:top+row*step,width:11,height:11,class:`gp-cell gp-level-${level}`});addTitle(cell,`${day.date}: ${fmt(count)} ${count===1?'commit':'commits'}`);chart.append(cell);
    });scrollChart(s,chart);
    const legend=el('div','gp-intensity');legend.append(el('span','','Less'));
    for(let i=0;i<5;i++){const e=el('span',`gp-swatch gp-level-${i}`);e.title=['0','1','2–3','4–7','8+'][i]+' commits';legend.append(e);}legend.append(el('span','','More'));s.append(legend);
  }
  function renderLanguages(root,data){
    const d=data.languages;if(!d)return;const s=section(root,'Languages','Public repository composition',d.status==='partial');
    const items=Array.isArray(d.items)?d.items.filter(i=>typeof i.name==='string'&&number(i.bytes||i.percent)>0):[];
    if(d.status==='unavailable'||!items.length){blank(s,'No language data available.');return;}
    const weights=items.map(i=>number(i.bytes||i.percent)),sum=weights.reduce((a,b)=>a+b,0);
    const bar=svg('svg',{viewBox:'0 0 1000 12',preserveAspectRatio:'none',role:'img','aria-label':'Repository language composition'});bar.classList.add('gp-language-bar');
    const legend=el('ul','gp-language-legend');let x=0;
    items.forEach((i,j)=>{const width=weights[j]/sum*1000,c=color(i.name);const segment=svg('rect',{x,y:0,width,height:12,fill:c});addTitle(segment,`${i.name} ${i.percent}%`);bar.append(segment);x+=width;
      const item=el('li');const swatch=svg('svg',{viewBox:'0 0 10 10','aria-hidden':'true',width:10,height:10});swatch.append(svg('rect',{width:10,height:10,fill:c}));item.append(swatch,el('span','gp-language-name',i.name),el('span','gp-muted',`${number(i.percent).toLocaleString('en',{maximumFractionDigits:2})}%`));legend.append(item);});s.append(bar,legend);
  }
  function renderWeekly(root,data){
    const d=data.weekly;if(!d)return;const weeks=Array.isArray(d.weeks)?d.weeks:[];
    const s=section(root,'Weekly code changes','',d.status==='partial');
    if(d.status==='unavailable'||!weeks.length){blank(s,'Code-change data unavailable.');return;}
    const adds=weeks.reduce((a,w)=>a+number(w.additions),0), dels=weeks.reduce((a,w)=>a+number(w.deletions),0);
    const totals=el('div','gp-line-totals');totals.append(el('span','gp-add',`+${fmt(adds)}`),el('span','gp-del',`−${fmt(dels)}`));s.querySelector('.gp-heading-meta').prepend(totals);
    const step=13,width=weeks.length*step,zero=63,scale=Math.max(1,...weeks.flatMap(w=>[number(w.additions),number(w.deletions)]));
    const chart=svg('svg',{viewBox:`0 0 ${width} 146`,role:'img','aria-label':`${fmt(adds)} additions, ${fmt(dels)} deletions over ${weeks.length} weeks`});chart.classList.add('gp-weekly-chart');
    chart.append(svg('line',{x1:0,y1:zero,x2:width,y2:zero,class:'gp-baseline'}));let previous=-1,last=-10;
    weeks.forEach((w,i)=>{const a=number(w.additions),d=number(w.deletions),x=i*step+1;
      for(const [v,cls,down] of [[a,'gp-add-bar',false],[d,'gp-del-bar',true]]){if(!v)continue;const h=Math.max(1,v/scale*57);const r=svg('rect',{x,y:down?zero:zero-h,width:10,height:h,class:cls});addTitle(r,`Week of ${w.start}: +${fmt(a)} / −${fmt(d)}`);chart.append(r);}
      const date=parse(w.start);if(Number.isFinite(date.getTime())&&date.getUTCMonth()!==previous){previous=date.getUTCMonth();if(i-last>=4&&i<=weeks.length-3){const t=svg('text',{x,y:140,class:'gp-axis'});t.textContent=month.format(date);chart.append(t);last=i;}}
    });scrollChart(s,chart);
  }
  async function get(name){const r=await fetch(new URL(name,base),{cache:'no-store',credentials:'same-origin'});if(!r.ok)throw new Error(`Statistics HTTP ${r.status}`);return r.json();}
  async function main(){
    const index=await get('index.json');const id=index.users?.[login.toLowerCase()];if(typeof id!=='string'||!/^[1-9][0-9]*$/.test(id))return;
    const data=await get(`u-${id}.json`);if(data.schema_version!==1||profile.querySelector('.gp-root'))return;
    const root=el('div','gp-root');renderCalendar(root,data);renderLanguages(root,data);renderWeekly(root,data);
    if(root.childElementCount)(bio||menu).after(root);
  }
  main().catch(e=>console.debug('Gitea Plus:',e.message));
})();
