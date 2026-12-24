// The session examples share a task, but each has its own local draft.
const sessionDemo=(()=>{
  Object.assign(svg,{
    side:'M3 4h18v16H3z M9 4v16', doc:'M5 2h9l5 5v15H5z M14 2v6h5 M9 12h6 M9 16h6',
    more:'M5 12h.2M12 12h.2M19 12h.2', stop:'M6 6h12v12H6z',
    diff:'M3 8h8M7 4v8m6 4h8', back:'M20 12H4l7-7m-7 7 7 7',fold:'m6 15 6-6 6 6',
    clip:'M20 12 11 21a6 6 0 0 1-8-8L14 2a4 4 0 0 1 6 6L9 19a2 2 0 0 1-3-3L16 6'
  })
  const cases={
    work:['Переписка','Что происходит в сессии','Раскрой строку действий. Наведи курсор на индикатор справа вверху и нажми на процент.','Детали по запросу','Оставить в ленте задачу, краткий план и вывод. Чтение файлов, команды и изменения собрать в одну строку. Ошибку или запрос разрешения всегда показывать отдельно.'],
    question:['Нужен ответ','Один вопрос останавливает ход','Сверни вопрос, перечитай переписку и вернись к выбору. Вариант можно заменить своим ответом.','Одно место для ответа','Пока агент ждёт, поле ввода относится к вопросу. Сворачиваем карточку до одной строки и сохраняем выбор. Цвет, подпись и действие объясняют, что продолжит работу.'],
    doc:['Ask Document','Решения рядом с доводами','Открой документ. Ответь на один вопрос и вернись в сессию. Открой его снова и перейди к оставшемуся вопросу.','Одна отправка','У каждого решения есть пример и последствия выбора. Рекомендация ничего не выбирает за тебя. Внизу виден прогресс. Переход в переписку сохраняет черновик.'],
    later:['После хода','Ход завершён. Можно ответить позже','Под итогом есть вопрос и предложение. Сделай выбор и нажми «Позже». Черновик останется в сессии, поле сообщения будет свободно.','Без сигнала тревоги','После хода предложения остаются рядом с результатом. Их можно открыть снова или отклонить. Отправка выбранного запускает новый ход.']
  }
  const questions=[
    ['Где считать лимит?','Отдельно для каждого проекта','Вместе для всех проектов'],
    ['Что делать с лишними?','Собрать в одну сводку','Отбросить без сводки']
  ]
  const offers=['В конце каждой минуты','Когда поток стихнет','Добавить счётчик пропущенных уведомлений']
  const fresh=()=>({answers:[],own:'',memo:'',message:'',picks:[],fold:false,expanded:false,reader:false,receipt:'',log:false,plan:false})
  const states=Object.fromEntries(Object.keys(cases).map(k=>[k,fresh()]))
  let mode='question',layout=innerWidth<600?'phone':innerWidth<980?'small':'mac',side=layout==='mac',pop=''
  const phone=()=>layout==='phone'
  const split=()=>layout==='split'
  const width=()=>phone()?368:original||split()?1280:layout==='small'?800:1080
  const height=()=>phone()?800:original||split()?800:680
  const esc=t=>String(t).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
  const button=(act,body,title='',cls='',attrs='')=>`<button data-do="${act}" class="${cls}" ${title?`title="${title}" aria-label="${title}"`:''} ${attrs}>${body}</button>`
  const group=(a,k)=>a.map(([v,t])=>button(v,t,'','',`aria-pressed="${v===k}"`)).join('')
  const end='<span class="grow"></span>'
  const row=(l,r)=>`<div class="s-row">${l}${end}${r}</div>`
  const toggle=(s)=>button('sidebar',icon('side',17),s?'Скрыть список · ⌃⌘S':'Показать список · ⌃⌘S','s-toggle')
  const count=s=>s.answers.filter(Boolean).length
  const waiting=s=>!s.receipt&&(mode==='question'||mode==='doc')
  const active=s=>!s.stopped&&(mode!=='later'||s.started)
  const status=s=>waiting(s)?'Ждёт ответа':s.stopped?'Остановлено':active(s)?'В работе':'Готово'
  const state=()=>states[mode]
  const shot=()=>phone()?$(mode==='doc'?'docShot':mode==='later'?'laterShot':'questionShot'):split()?$('splitShot'):scenes[3].querySelector('img')
  function controls(){
    $('scenarios').innerHTML=`<div>${group(Object.keys(cases).map(k=>[k,cases[k][0]]),mode)}</div>
      <div>${group([['mac','Mac'],['small','800'],['split','С Neovim'],['phone','iPhone']],layout)}</div>`
    const [,title,caption,why,note]=cases[mode]
    $('title').textContent=title
    $('caption').textContent=original?shot().alt+'. Это снимок из реестра. Данные в примере условные.':
      layout==='small'?'Подведи курсор к левому верхнему углу или нажми ⌃⌘S. Список откроется поверх переписки. '+caption:phone()&&mode==='work'?'Нажми на процент вверху, чтобы посмотреть модель и расход. Открой список действий под планом.':caption
    $('why').textContent=why
    $('note').textContent=note
    $('source').textContent=original?'Снимок · 23 декабря':width()+' × '+height()+' · макет'
    $('test').innerHTML=original?'Реестр экранов Clubmate · '+(phone()?'iPhone':'Mac · '+(split()?'с редактором':'запрос разрешения, 1280 × 800')):
      'Демо · данные условные, без отправки '+button('reset','Сначала')+
      (phone()?'':(state().reader?'':button('info','Контекст и расход'))+button('sidebar',side?'Скрыть список':'Показать список'))
  }
  function sidebar(s){
    return `<aside class="s-side">
      <div class="s-row"><i class="lights"></i>${toggle(true)}<b>Agents</b>${end}⌕　＋</div>
      <div class="s-search">⌕　Search sessions</div>
      ${waiting(s)?`<div class="s-needs"><div class="s-row">Needs you ${end} 1</div>${icon(mode==='doc'?'doc':'wait')} ${mode==='doc'?'Лимит и сводка':'Где считать лимит?'}</div>`:''}
      <div class="s-sub">⌄　⑂ main</div>
      <div class="s-selected">${icon(waiting(s)?'wait':'star',14)} Лимит уведомлений</div>
      <div class="s-sub">　◌　Поиск по истории</div><div class="s-sub">　✓　Команды редактора</div>
      <div class="s-sub">⌄　Runs</div><div class="s-sub">　　↳ Review loop</div>${end}
      <div class="s-sub">⌃　Service</div><div class="s-sub">⌃　Land gates</div><div class="s-sub">⌃　Graphs</div>
    </aside>`
  }
  function tag(s){
    const percent=button('info','<i class="s-ring"></i> 38%','Модель, контекст и расход','s-meter')
    const more=button('more',icon('more',19),'Другие действия')
    const stats=pop?`<div class="s-pop">
      ${row('<b>'+({info:'Лимит уведомлений',more:'Действия',times:'Время и токены',stop:'Остановить ход?'})[pop]+'</b>',button('close',icon('close'),'Закрыть'))}
      ${pop==='info'?`
        ${row('Модель','Claude Sonnet 4.5')}${row('Ветка','main')}${row('Начало','09:14 · 6 мин')}
        <div class="s-rule"></div>${row('Контекст','76k / 200k · 38%')}<div class="s-track"><i></i></div>
        ${row('Лимит за 5 ч','24%')}${row('За 7 дней','11%')}
        ${button('times','Время и токены　→','','s-link')}`:
        pop==='times'?`<small>Текущий пример · последний ход</small>${row('Время','1 мин 42 с')}${row('Ввод без кэша','8 140')}${row('Из кэша','24 880')}${row('Ответ','1 260')}${button('info','← К сессии','','s-link')}`:
        pop==='stop'?button('stopNow','Остановить ход','','s-danger')+button('close','Отмена'):
        button('info','Модель и контекст')+button('times','Время и токены')+button('diff','Показать изменения')+(active(s)?button('stop','Остановить…','','s-danger'):'')}
    </div>`:''
    if(phone())return `<div class="s-mobile-head"><span>Лимит уведомлений<small>${status(s)||'Сессия'}</small></span>${end}${percent}${more}</div>${stats}`
    return `<div class="s-tag ${pop?'pinned':''}">
      <div class="s-extra"><b>Лимит уведомлений</b>
      ${active(s)?button('stop',icon('stop'),'Остановить ход'):''}
      ${button('diff',icon('diff'),'Показать изменения')}${more}</div>
      ${waiting(s)?button('focus',icon('wait',14),'К вопросу','s-warn'):''}${percent}</div>${stats}`
  }
  function history(s){
    const done=mode==='later'
    return `<div class="s-history" id="history"><div class="s-flow">
      <div class="s-user">Сборка шлёт десятки уведомлений подряд. Ограничь их, чтобы я видел сообщения и от других проектов.</div>
      <p>Проверила, как проходят уведомления. Сейчас все проекты используют одну очередь.</p>
      <div class="s-plan">${button('plan',icon(s.plan?'fold':'down',13)+' План · '+(done?'3 из 3':'1 из 3')+end+(done?'Готово':'Лимит уведомлений'))}
        ${s.plan?'<div>✓　Проверить очередь<br>'+(done?'✓':'◉')+'　Добавить ограничение<br>'+(done?'✓':'○')+'　Проверить два проекта</div>':''}</div>
      ${button('log',icon(s.log?'fold':'down',13)+' 3 действия · 2 файла · <span class="s-good">+3</span> −0','','s-log')}
      ${s.log?`<div class="s-code">✓　Поиск　bus.Publish<br>✓　Чтение　notify.go<br>✓　Правка　notify_test.go<pre>+ send("build", 20)\n+ send("chat", 1)\n+ assertDelivered("chat")</pre></div>`:''}
      <p>${done?'Готово. У каждого проекта свой лимит. Из 20 сообщений сборки сразу придут 10, остальные войдут в сводку. Сообщение чата придёт сразу.':'Воспроизвела на двух проектах. Сборка заняла все 10 мест. Из-за этого сообщение чата пришлось бы отложить.'}</p>
      ${done?'<div class="s-good">✓　Проверены оба проекта</div>':mode==='work'?(s.stopped?'':'<div class="s-good">◉　Сравниваю лимиты…</div>'):mode==='doc'?'<p>Собрала два связанных решения в одном документе. Там видно, какие сообщения дойдут сразу.</p>':'<p>Предлагаю считать лимит отдельно для каждого проекта. Тогда сборка не задержит чат.</p>'}
      ${s.receipt?`<div class="s-record">${esc(s.receipt)}</div>`:''}
      ${s.queued?`<div class="s-record">В очереди · ${esc(s.queued)}</div>`:''}
      ${done&&!s.closed?later(s):''}
    </div></div>`
  }
  function choices(s,i){
    return questions[i].slice(1).map((text,j)=>button('pick'+i+j,
      `<i></i><span>${text}${j===0?'<small>Рекомендую</small>':''}</span>`,'','s-choice',`aria-pressed="${s.answers[i]===text}"`)).join('')
  }
  function later(s){
    return `<div class="s-later">${button('offers',icon(s.expanded?'fold':'down',15)+' После хода · 2 пункта'+end+'<small>По желанию</small>')}
      ${s.expanded?'<b>Когда присылать сводку?</b>'+offers.map((t,i)=>
        (i===2?'<div class="s-optional">Предложение</div>':'')+button('offer'+i,'<i></i>'+t,'','s-choice',`aria-pressed="${!!s.picks[i]}"`)).join('')+
        `<div class="s-row">${button('no','Отклонить','Отклонить оба пункта без нового хода')}${button('offers','Позже')}${end}${button('take','Начать ход','','send',s.picks.some(Boolean)?'':'disabled')}</div>`:
        s.picks.some(Boolean)?'<small>Сохранён выбор · '+s.picks.filter(Boolean).length+'</small>':''}</div>`
  }
  function field(key,value,placeholder){
    return `<textarea rows="1" data-field="${key}" aria-label="${placeholder}" placeholder="${placeholder}">${esc(value)}</textarea>`
  }
  function dock(s){
    if(waiting(s)){
      if(mode==='doc')return `<div class="s-ask">${row(icon('doc',17)+' Ask Document · нужен ответ',count(s)+' из 2')}
        <h3>Лимит и сводка уведомлений</h3>${row('<small>Ход приостановлен</small>',button('read',count(s)?'Продолжить':'Открыть документ','','send'))}</div>`
      return `<div class="s-ask">
        ${button('fold',icon('wait')+' Нужен ответ'+end+(s.fold?'Показать':'Ход приостановлен')+icon(s.fold?'fold':'down',14),'Свернуть или раскрыть вопрос · ⌥Q','s-fold')}
        ${s.fold?'':`<h3>Где считать лимит?</h3>${choices(s,0)}
        <div class="s-entry">${field('own',s.own,'Свой ответ…')}${button('voice',icon('mic',17),'Пример диктовки')}</div>
        <div class="s-row">${button('convert',icon('doc')+' Ask Document','Попросить контекст в документе · ⌥D')}${end}
        ${button('answer','Ответить','','send',s.answers[0]||s.own.trim()?'':'disabled')}</div>`}</div>`
    }
    return `<div class="s-compose">${field('message',s.message,active(s)?'Добавить в очередь…':'Сообщение…')}
      <div class="s-row">${button('info','Claude '+icon('down',12),'Модель и контекст')}${end}${button('voice',icon('mic',17),'Пример диктовки')}
      ${button('send',active(s)?'В очередь':'Отправить','','send',s.message.trim()?'':'disabled')}</div></div>`
  }
  function reader(s){
    const n=count(s)
    return `<div class="s-reader">
      <div class="s-row">${button('back',icon('back')+' Сессия')}${end}<span class="s-warn">Нужен ответ</span></div>
      <div id="paper"><div>
      <small>ASK DOCUMENT　/　ЛИМИТ УВЕДОМЛЕНИЙ</small>
      <h2>Что пропускать сразу?</h2>
      <p>Пока сборка присылает 20 событий, в чате появляется одно сообщение. Возьмём лимит 10 за минуту. От первого решения зависит, попадёт ли чат в очередь. От второго — что увидишь позже.</p>
      <h3 id="q0">1. ${questions[0][0]}</h3>
      <div class="s-evidence">
        <small>Доставлено сразу · пример за минуту</small>
        <div>Общий <i></i><b>10 + 0</b></div>
        <div>По проектам <i></i><b>10 + 1</b></div>
        <small><span class="s-good">● Сборка</span>　<span style="color:#8ac6ef">● Чат</span></small>
      </div>
      <p>У отдельных лимитов нет общей границы в 10 сообщений. Зато шум одного проекта не мешает остальным.</p>
      ${choices(s,0)}
      <h3 id="q1">2. ${questions[1][0]}</h3>
      <p>Через минуту сборка может прислать одно сообщение вместо десяти. Без сводки экран будет тише, но ты не узнаешь, сколько событий пропущено.</p>
      <div class="s-evidence">${icon('list',15)}　Сборка · ещё 10 событий за минуту</div>
      ${choices(s,1)}
      <label>Комментарий к ответам${field('memo',s.memo,'Например, ошибки показывать всегда')}</label>
      </div></div>
      <div class="s-bottom s-row"><span>${n} из 2</span>${end}
        ${n===2?button('submitDoc','Отправить ответы','','send'):button('nextQ',n?'К пропущенному ↓':'К вопросу ↓','','send')}
      </div></div>`
  }
  function draw(){
    const s=state()
    controls()
    const root=$('demo')
    root.className=[layout,side?'has-side':'',waiting(s)?'waiting':''].join(' ')
    root.replaceChildren()
    const raster=shot().cloneNode()
    raster.removeAttribute('id')
    raster.hidden=false
    raster.className='s-raster'
    root.append(raster)
    if(!original){
      if(!phone()){
        root.insertAdjacentHTML('beforeend',side?sidebar(s):'<div class="s-top s-row"><i class="lights"></i>'+toggle(false)+'</div>')
      }
      if(side&&layout!=='mac')root.insertAdjacentHTML('beforeend',button('sidebar','','Закрыть список','s-scrim'))
      if(!side&&!phone()&&!split())root.insertAdjacentHTML('beforeend','<div class="s-name">◫　Лимит уведомлений</div>')
      const content=s.reader?reader(s):tag(s)+history(s)+dock(s)
      root.insertAdjacentHTML('beforeend',`<div class="s-pane">${content}</div>`)
      if(!phone())root.insertAdjacentHTML('beforeend',button('capture',icon('plus',18),'Быстрый ввод · ⌥⌘N','s-plus'))
      if($('history'))$('history').scrollTop=$('history').scrollHeight
      if($('paper'))$('paper').scrollTop=s.scroll||0
    }
    fit()
  }
  function updateField(key,value){
    const s=state()
    s[key]=value
    if(key==='memo')return
    const own=key==='own'
    if(own){
      s.answers=[]
      $('demo').querySelectorAll('.s-choice').forEach(b=>b.setAttribute('aria-pressed','false'))
    }
    const b=$('demo').querySelector(own?'[data-do="answer"]':'[data-do="send"]')
    b.disabled=!value.trim()
  }
  function act(a){
    const s=state(),before=pop
    const y=$('history')?.scrollTop
    if($('paper'))s.scroll=$('paper').scrollTop
    pop=''
    if(Object.hasOwn(cases,a))mode=a
    else if(['mac','small','split','phone'].includes(a)){
      layout=a
      side=a==='mac'
    }
    else if(a==='reset')states[mode]=fresh()
    else if(a==='sidebar')side=!side
    else if(a==='capture')return openQuick()
    else if(['info','more','times','stop'].includes(a))pop=a===before?'':a
    else if(a==='stopNow'){s.receipt='Ход остановлен';s.stopped=true}
    else if(a==='diff')s.log=true
    else if(a==='plan'||a==='log'||a==='fold')s[a]=!s[a]
    else if(a==='focus')s.fold=false
    else if(a==='convert'){
      mode='doc'
      const d=state()
      if(d.receipt)states.doc=fresh()
      if(s.answers[0])state().answers[0]=s.answers[0]
      if(s.own.trim()&&!state().memo)state().memo=s.own.trim()
      state().reader=true
    }
    else if(a==='read'||a==='back')s.reader=a==='read'
    else if(a==='nextQ'){
      const q=s.answers[0]?'q1':'q0'
      const scale=$('canvas').getBoundingClientRect().width/width()
      $('paper').scrollTop+=($(q).getBoundingClientRect().top-$('paper').getBoundingClientRect().top)/scale-8
      return
    }
    else if(a.startsWith('pick')){
      s.answers[a[4]]=questions[a[4]][Number(a[5])+1]
      s.own=''
    }
    else if(a==='answer')s.receipt='Ответ принят · '+(s.own.trim()||s.answers[0])+' · Ход продолжен'
    else if(a==='submitDoc'){
      s.reader=false
      s.receipt='Ответы приняты · '+[...s.answers,s.memo.trim()].filter(Boolean).join(' · ')+' · Ход продолжен'
    }
    else if(a==='offers')s.expanded=!s.expanded
    else if(a.startsWith('offer')){
      const i=Number(a[5])
      s.picks[i]=!s.picks[i]
      if(i<2)s.picks[1-i]=false
    }
    else if(a==='take'){s.started=s.closed=true;s.receipt='Начат новый ход · '+offers.filter((_,i)=>s.picks[i]).join(' · ')}
    else if(a==='no'){s.closed=true;s.receipt='Оба пункта закрыты · Ход завершён'}
    else if(a==='send'){
      if(active(s))s.queued=s.message.trim()
      else {s.receipt='Начат новый ход · '+s.message.trim();s.started=true;s.stopped=false}
      s.message=''
    }
    else if(a==='voice'){
      const el=$('demo').querySelector('textarea')
      el.setRangeText('Ошибки показывай сразу.',el.selectionStart,el.selectionEnd,'end')
      updateField(el.dataset.field,el.value)
      el.focus({preventScroll:true})
      return
    }
    draw()
    if($('history')&&y!=null&&(pop||a==='close'||a==='sidebar'&&layout!=='mac'))$('history').scrollTop=y
    if(a==='diff'&&$('history'))$('demo').querySelector('.s-log')?.scrollIntoView({block:'nearest'})
  }
  document.addEventListener('click',e=>{
    if(page!==5||quick)return
    const b=e.target.closest('button[data-do]')
    if(b)act(b.dataset.do)
    else if(pop&&!e.target.closest('.s-pop,.s-tag,.s-mobile-head')&&e.target.closest('#demo')){
      pop=''
      $('demo').querySelector('.s-pop')?.remove()
      $('demo').querySelector('.s-tag')?.classList.remove('pinned')
    }
  })
  $('demo').oninput=e=>updateField(e.target.dataset.field,e.target.value)
  $('demo').addEventListener('scroll',e=>{if(e.target.id==='paper')state().scroll=e.target.scrollTop},true)
  function key(e){
    if(e.key==='Escape'&&(pop||state().reader||side&&layout!=='mac'))act(side&&layout!=='mac'?'sidebar':pop?'close':'back')
    if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'&&!phone()){e.preventDefault();act('sidebar')}
    if(e.altKey&&e.metaKey&&e.code==='KeyN'&&!phone()){e.preventDefault();openQuick()}
    if(e.altKey&&waiting(state())){
      if(e.code==='KeyQ'){e.preventDefault();act(mode==='doc'?(state().reader?'back':'read'):'fold')}
      if(e.code==='KeyD'&&mode==='question'){e.preventDefault();act('convert')}
    }
  }
  return {draw,width,height,key}
})()
