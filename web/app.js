'use strict';
const $=id=>document.getElementById(id);
const names=['Толщина','Продольная нагрузка','Поперечная нагрузка'], units=['мм','Н','Н'];
const params=['Вода / гипс','Плотность смеси, кг/м³','Зазор, мм','Скорость, м/мин','Температура, °C','Время сушки, мин'];
const fmt=(v,d=1)=>v.toLocaleString('ru-RU',{minimumFractionDigits:d,maximumFractionDigits:d});
const triplet=y=>y.map((v,i)=>fmt(v,i?1:2)+' '+units[i]).join(' · ');
const bounds=k=>[fmt(12+.05*k,2)+'–'+fmt(13-.05*k,2)+' мм','от '+(550+10*k)+' Н','от '+(210+5*k)+' Н'];
const pill=alarm=>'<span class="pill '+(alarm?'warn':'')+'">'+(alarm?'Проверить':'В границах')+'</span>';
const titles={control:'Прогноз качества',history:'Журнал листов',model:'Качество модели',options:'Настройки стенда'};
let s,tab,busy=false,editing=null,prev='';
function page(){
 tab=Object.hasOwn(titles,location.hash.slice(1))?location.hash.slice(1):'control';
 document.querySelectorAll('section').forEach(x=>x.hidden=x.id!==tab);
 document.querySelectorAll('nav a').forEach(x=>x.classList.toggle('active',x.hash==='#'+tab));
 $('tools').hidden=tab!=='control';$('tools').style.display=tab==='control'?'flex':'none';
 $('heading').textContent=titles[tab];if(s)render(true);
}
function notice(t=''){$('notice').hidden=!t;$('notice').textContent=t}
async function sync(payload){
 if(busy)return;
 busy=true;
 try{
  const r=await fetch(payload?'/api/action':'/api/state',payload?{method:'POST',headers:{'Content-Type':'application/json','X-GKL':'1'},body:JSON.stringify(payload)}:{});
  if(!r.ok){let t=await r.text();if($('modal').open)$('feedback').textContent=t;else notice(t);return}
  s=await r.json();
  $('live').textContent=s.Running?'Автоподача · '+s.Seconds+' с':'Сервер на связи';$('live').className='';
  if(payload){$('modal').close();notice(payload.Action==='settings'?'Настройки применены':payload.Action==='train'?'Активирована версия '+s.Version:'')}
  else if(s.Notice)notice(s.Notice);
  let stamp=[s.Total,s.Trials,s.Running,s.Version,s.Margin,s.Seconds].join();
  if(payload||prev!==stamp){render(true);prev=stamp}
 }catch(err){$('live').textContent='Нет связи';$('live').className='down';console.error(err)}
 finally{busy=false}
}
function plot(){
 const j=$('metric').selectedIndex, rows=s.Records.slice(0,24).reverse();
 const lines=[[12,13],[550],[210]][j];
 const series=rows.flatMap(r=>r.Lab?[r.Y[j],r.Lab[j]]:[r.Y[j]]);
 const step=[.5,50,20][j],lo=Math.floor((Math.min(...series,...lines)-step*.15)/step)*step,hi=Math.ceil((Math.max(...series,...lines)+step*.15)/step)*step;
 const X=i=>55+610*i/Math.max(1,rows.length-1), Y=v=>18+202*(hi-v)/(hi-lo);
 let g='<svg role="img" aria-label="Последние прогнозы по номеру листа" viewBox="0 0 690 258">';
 for(let v=lo;v<=hi+.0001;v+=step)g+='<path d="M55 '+Y(v)+'H665" stroke="#e6edeb"/><text x="44" y="'+(Y(v)+5)+'" text-anchor="end">'+fmt(v,j?0:1)+'</text>';
 for(let v of lines)g+='<path d="M55 '+Y(v)+'H665" stroke="#c47539" stroke-width="1.6" stroke-dasharray="6 5"/>';
 g+='<polyline fill="none" stroke="#167568" stroke-width="2.8" stroke-linejoin="round" points="'+rows.map((r,i)=>X(i)+','+Y(r.Y[j])).join(' ')+'"/>';
 rows.forEach((r,i)=>{
  if(i%4===0||i===rows.length-1)g+='<text text-anchor="middle" x="'+X(i)+'" y="247">№'+r.ID+'</text>';
  const alert=r.Reasons.includes(names[j]);
  g+='<circle cx="'+X(i)+'" cy="'+Y(r.Y[j])+'" r="4" fill="'+(alert?'#c47539':'#167568')+'" stroke="white"><title>№'+r.ID+' · '+triplet(r.Y)+'</title></circle>';
  if(r.Lab)g+='<circle cx="'+X(i)+'" cy="'+Y(r.Lab[j])+'" r="3.7" fill="#4057a2" stroke="white"><title>Проба №'+r.ID+' · '+triplet(r.Lab)+'</title></circle>';
 });
 $('plot').innerHTML=g+'</svg>';
}
function historyRows(){
 const f=$('filter').selectedIndex;
 const data=s.Records.filter(r=>String(r.ID).includes($('search').value.trim())&&[true,r.Alarm,!r.Lab,!!r.Lab][f]);
 $('rows').innerHTML=data.map(r=>'<tr><td><button data-sheet="'+r.ID+'">№ '+r.ID+'</button></td><td>'+r.Stamp+'</td><td>v'+r.Version+'</td>'+r.Y.map((v,i)=>'<td>'+fmt(v,i?1:2)+'</td>').join('')+'<td>'+pill(r.Alarm)+'</td><td><button data-lab="'+r.ID+'">'+(r.Lab?'Открыть':'Добавить')+'</button></td></tr>').join('')||'<tr><td colspan="8">Нет подходящих записей</td></tr>';
}
function table(h,rows){
 return '<table><thead><tr>'+h.map(v=>'<th>'+v+'</th>').join('')+'</tr></thead><tbody>'+rows.map(r=>'<tr>'+r.map(v=>'<td>'+v+'</td>').join('')+'</tr>').join('')+'</tbody></table>';
}
function regime(r){return params.map((n,i)=>'<div class="param"><span>'+n+'</span><strong>'+fmt(r.X[i],[3,0,2,1,1,1][i])+'</strong></div>').join('')}
function render(){
 const r=s.Records[0],rep=s.Report;
 $('auto').textContent=s.Running?'Ⅱ Остановить':'▷ Автоподача';
 ['step','manual','train'].forEach(id=>$(id).disabled=s.Running);
 $('sheet').innerHTML='<strong>Лист № '+String(r.ID).padStart(4,'0')+'</strong>　'+r.Stamp+' МСК　·　Модель v'+r.Version;
 $('flag').innerHTML=r.Alarm?'<span class="pill warn">Проверить · '+r.Reasons.join(', ')+'</span>':'<span class="pill">В контрольных границах</span>';
 $('cards').innerHTML=names.map((n,i)=>'<article class="'+(r.Reasons.includes(n)?'risk':'')+'"><span class="icon">'+['↕','↔','↗'][i]+'</span><div class="sub">'+n+'</div><div class="val">'+fmt(r.Y[i],i?1:2)+' <span>'+units[i]+'</span></div><div class="hint">Ориентир · '+bounds(r.Margin)[i]+'</div></article>').join('');
 $('inputs').innerHTML=regime(r);plot();
 $('stats').textContent=s.Total+' листов · '+s.Alerts+' предупреждений · '+s.Trials+' проб';
 historyRows();
 $('version').textContent='Версия '+s.Version+' · '+(rep.Degree===2?'квадратичная':'линейная')+' регрессия';
 $('samples').textContent='Обучение — '+(1200+rep.Extra)+' наблюдений, проверка — 300, тест — 300.';
 $('scores').innerHTML=table(['Показатель','MAE медианы','RMSE','P95','MAE модели'],names.map((n,i)=>[n+', '+units[i],...[rep.Base.MAE,rep.Test.RMSE,rep.Test.P95,rep.Test.MAE].map(a=>fmt(a[i],i?2:3))]));
 $('training').textContent='Проб в журнале — '+s.Trials+'. Учтено в версии — '+rep.Extra+'.';
 $('errors').innerHTML=table(['Запас','Выявлено','Ложные тревоги','Пропущено','Верно без тревоги'],rep.Matrices.map((m,i)=>[['Без запаса','Умеренный','Повышенный'][i],m.TP,m.FP,m.FN,m.TN]));
 $('seconds').value=s.Seconds;
 $('margins').innerHTML=[0,1,2].map(k=>'<label><input type="radio" name="margin" value="'+k+'" '+(k===s.Margin?'checked':'')+'><div><strong>'+['Без запаса','Умеренный','Повышенный'][k]+'</strong><br>'+bounds(k).join('　·　')+'</div></label>').join('');
}
function openEditor(mode,r){
 editing={Action:mode,ID:r.ID};const manual=mode==='manual',read=mode==='view'||(!manual&&r.Lab);
 $('title').textContent=manual?'Новый прогноз':(mode==='view'?'Режим':'Проба')+' · лист № '+r.ID;
 $('feedback').textContent='';$('submit').hidden=!!read;
 let desc='<p>Прогноз　'+triplet(r.Y)+'</p>';
 if(mode==='view')$('fields').innerHTML=regime(r)+desc+'<p>Версия '+r.Version+' · запас '+r.Margin+' · '+(r.Source==='demo'?'генератор':'ручной ввод')+'</p>';
 else if(read)$('fields').innerHTML=desc+'<p>Проба　'+triplet(r.Lab)+'</p>'+table(['Показатель','Проба − прогноз'],names.map((n,j)=>[n,fmt(r.Lab[j]-r.Y[j],j?1:2)+' '+units[j]]));
 else{
  const a=manual?params:names.map((n,i)=>n+', '+units[i]),min=manual?[.54,1000,11.9,20,135,30]:[8,.1,.1],max=manual?[.76,1300,13.3,60,185,60]:[18,2000,1000];
  $('fields').innerHTML=(manual?'':desc)+a.map((v,i)=>'<label>'+v+'<input required type="number" step="any" min="'+min[i]+'" max="'+max[i]+'" placeholder="'+min[i]+'–'+max[i]+'" value="'+(manual?r.X[i]:'')+'"></label>').join('');
  $('submit').textContent=manual?'Рассчитать и сохранить':'Записать пробу';
 }
 $('modal').showModal()
}
$('editor').onsubmit=e=>{e.preventDefault();if($('submit').hidden)return;editing[editing.Action==='manual'?'X':'Lab']=Array.from(document.querySelectorAll('#fields input'),v=>Number(v.value));sync(editing)};
$('cancel').onclick=()=>$('modal').close();
$('rows').onclick=e=>{let d=e.target.dataset;if(d.lab||d.sheet)openEditor(d.lab?'lab':'view',s.Records.find(r=>r.ID===(+(d.lab||d.sheet))))};
$('config').onsubmit=e=>{e.preventDefault();sync({Action:'settings',Seconds:+$('seconds').value,Margin:+new FormData(e.target).get('margin')})};
$('manual').onclick=()=>openEditor('manual',s.Records[0]);
$('auto').onclick=()=>sync({Action:s.Running?'stop':'start'});
for(let id of ['train','step'])$(id).onclick=()=>sync({Action:id});
$('metric').onchange=plot;$('filter').onchange=historyRows;$('search').oninput=historyRows;
window.onhashchange=page;page();sync();setInterval(()=>sync(),1500);
