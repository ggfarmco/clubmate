// Only aggregates from the local preview. The portable prototype uses examples.
window.macTimes=(()=>{
const categories={
   tools:['Инструменты','var(--green)'],model:['Модель','#71bfb1'],user:['Ответ пользователя','#d6a461'],
   child:['Другие агенты','#979dda'],slot:['Очередь','#a3acb2'],checks:['Проверки','#9abb64'],
   gate:['Согласование','#ca907d'],unknown:['Без замера','var(--dim)']
 }
 function demo(session,days){
   const n=session?1:days===7?84:326
   const parts={tools:246000*n,model:172000*n,user:62000*n}
   const tools=[['go test',3,126000,37000,61000,1,3820],['node',5,72000,12000,27000,0,2430],['git diff',6,36000,6000,9000,0,1270],['rg',10,12000,1000,2200,0,860]]
   return {total:480000*n,turns:4*n,out:6140*n,sessions:n,parts,
    tools:tools.map(([name,calls,total,median,p95,failed,tokens])=>({name,calls:calls*n,total:total*n,median,p95,longest:p95,failed:failed*n,tokens:tokens*n}))}
 }
 const number=n=>n==null?'—':n.toLocaleString('ru-RU')
 function duration(ms){
   if(ms==null)return '—'
   if(ms<1000)return ms+' мс'
   const seconds=Math.round(ms/1000),minutes=Math.floor(seconds/60)
   if(minutes>=60)return number(Math.floor(minutes/60))+' ч '+minutes%60+' мин'
   return (minutes?minutes+' мин ':'')+seconds%60+' с'
 }
 function link(state){
   return btn('times:workspace',icon('clock')+'Time and tokens'+flex+icon('arrow',13),'session-link time-entry'+(state?.scope==='workspace'?' here':''))
 }
 function tool(t){
   return `<details class="timing-tool"><summary>${icon('arrow',13)}<b>${safe(t.name)}</b><span>${number(t.calls)}</span><span>${duration(t.total)}</span><span>${duration(t.p95)}</span><span>${number(t.failed)}</span><span>${number(t.tokens)}</span></summary>
   <div>Медиана · ${duration(t.median)}　 Самый долгий вызов · ${duration(t.longest)}</div></details>`
 }
 function page(state,c,side){
   const session=state.scope==='session'
   const real=window.macSample?.timing?.[session?(c.main?'session':''):state.days]
   const data=real||demo(session,state.days)
   const parts=Object.entries(categories).filter(([k])=>data.parts[k])
   const prefix=side?'':'<i class="lights"></i>'+btn('toggleList',icon('panel'),'bare','Показать список')
   const scope=session?btn('times:workspace','Весь проект'+icon('arrow',12),'bare'):
     `<div class="time-period">${tabs({7:'7 дней',30:'30 дней'},String(state.days),'timesRange')}</div>`
   const stat=(label,value)=>`<div><small>${label}</small><strong>${value}</strong></div>`
   return row(prefix+btn('timesBack',icon('back')+'К сессии','bare')+'<b>Time and tokens</b>',scope,'titlebar')+
    `<div id="body" class="ws-body"><div class="ops timing">
    <small>${session?'Сессия':'Рабочее пространство'} · ${real?'Данные на 24 декабря':'Пример'}</small>
    <h2>${session?safe(c.title):'clubmate'}</h2>
    <div class="time-stats">${stat('Суммарное время',duration(data.total))}${stat('Токены ответа',data.out==null?'Нет данных':number(data.out))}${stat('Ходы',number(data.turns))}${session?'':stat('Сессии',number(data.sessions))}</div>
    <h3>На что ушло время</h3>
    <div class="time-bar" aria-hidden="true">${parts.map(([k,[,color]])=>`<i style="flex:${data.parts[k]};background:${color}"></i>`).join('')}</div>
    <div class="time-key">${parts.map(([k,[name,color]])=>`<span><i style="background:${color}"></i>${name} <b>${duration(data.parts[k])}</b></span>`).join('')}</div>
    <h3>Инструменты по суммарному времени</h3>
    <div class="timing-table"><div class="time-cols"><span></span><span>Инструмент</span><span>Вызовы</span><span>Время</span><span title="95% вызовов заняли не больше этого времени">P95</span><span>Ошибки</span><span>Токены</span></div>
    ${data.tools.map(tool).join('')}</div>
    <p><small>Время параллельных сессий суммируется. Часть замеров приблизительна. Прочерк означает, что данных нет.</small></p></div></div>`
 }
 return {page,link}
})()
