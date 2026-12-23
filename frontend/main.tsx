import {useEffect, useState, useRef} from 'react'
import {createRoot} from 'react-dom/client'
import {titles, labels, fields, kinds, localTime, payload, money, product, series, conflictMessage} from './model.ts'
import type {Balance, Data, Row, Resource} from './model.ts'
import {portfolio, movement, formatValue, type Portfolio} from './portfolio.ts'
import './style.css'

const pages = {home:'Resumen', portfolio:'Portafolio', analysis:'Análisis', more:'Más', settings:'Configuración', ...titles}
type Page = keyof typeof pages
const resources = Object.keys(titles) as Resource[]
const icons = {
  analysis:'M2 18 9 10l4 4 9-10m-7 0h7v7',
  settings:'M3 6h5m4 0h9M3 17h10m4 0h4M8 3v6h4V3ZM13 14v6h4v-6Z',
  more:'M4 12h1m6 0h1m6 0h1',
  home:'M3 10 12 3l9 7v11h-6v-7H9v7H3Z',
  portfolio:'M4 20v-5m5 5V9m5 11V5m5 15V2',
  transactions:'M2 7h19l-5-5M22 17H3l5 5',
  prices:'M3 19 10 12l4 3 7-11m-7 0h7v7',
  assets:'M12 2 2 8l10 6 10-6ZM2 12l10 6 10-6M2 16l10 6 10-6',
  platforms:'M2 8 12 2l10 6ZM5 11v7m7-7v7m7-7v7M2 21h20'
}
const dollars:Record<string,string> = {mep:'MEP',ccl:'CCL',oficial:'Oficial',cripto:'Cripto'}
const day = (iso:unknown)=>new Date(String(iso)).toLocaleDateString('es-AR')
const today = ()=>new Date().toLocaleDateString('es-AR',{dateStyle:'full'})
const nameOf = (rows:Row[], id:unknown)=> {
  const row=rows.find(r=>r.id===id)
  return String(row?.ticker ?? row?.name ?? '#'+String(id))
}

async function api(path:string, method='GET',body?:object) {
  const res=await fetch('/api/v1/'+path,{method,headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
  if(res.status===204) return
  if(!res.ok){
    const error=await res.json().catch(()=>null)
    if(res.status===409) throw Error(conflictMessage(error))
    if(res.status===422) throw Error('Una venta supera la tenencia. Revisá los movimientos. '+(error?.error??''))
    throw Error(error?.error || 'No se pudo completar la solicitud.')
  }
  return res.json()
}

function Chart({data}:{data:Data}) {
  const [key,setKey]=useState('')
  const [months,setMonths]=useState(6)
  const options=Array.from(new Set(data.prices.map(p=>p.asset_id+' '+p.currency)))
  const start=new Date()
  start.setMonth(start.getMonth()-months)
  const recent=data.prices.filter(p=>!months||Date.parse(String(p.quoted_at))>=start.getTime())
  const counts=new Map<string,number>()
  for(const p of recent){
    const k=p.asset_id+' '+p.currency
    counts.set(k,(counts.get(k)??0)+1)
  }
  const selected=options.includes(key)?key:options.find(k=>(counts.get(k)??0)>1)??options[0]
  const [id,unit]=(selected??'').split(' ')
  const rows=series(recent,Number(id),unit)
  const [hover,setHover]=useState<number>()
  const point=rows[hover??-1]??rows.at(-1)
  // Only normalized pixel coordinates use numbers. Keep labels and values exact.
  const scale=rows.reduce((m,r)=>Math.max(m,String(r.price).split('.')[1]?.length??0),0)
  const values=rows.map(r=>{
    const [a,b='']=String(r.price).split('.')
    return BigInt(a+b.padEnd(scale,'0'))
  })
  const low=values.reduce((a,b)=>a<b?a:b,values[0])
  const high=values.reduce((a,b)=>a>b?a:b,values[0])
  const coords=values.map((v,i)=>[i*1000/Math.max(values.length-1,1),high===low?90:168-Number((v-low)*156n/(high-low))])
  const line=coords.map(c=>c.join(',')).join(' ')
  return <section className="chart">
    <div className="spread"><h3>Precio por activo</h3>
      {selected&&<select aria-label="Serie" value={selected} onChange={e=>{setKey(e.target.value);setHover(undefined)}}>
        {options.map(k=><option key={k} value={k}>{nameOf(data.assets,Number(k.split(' ')[0]))} · {k.split(' ')[1]}</option>)}
      </select>}
      {point&&<strong><span className="desktop">{day(point.quoted_at)} · </span>{unit} {money(String(point.price))}</strong>}
    </div>
    {rows.length>1?<><svg className="plot" viewBox="0 0 1000 180" preserveAspectRatio="none" role="img" aria-label="Evolución por cotización, de menor a mayor fecha"
      onPointerLeave={()=>setHover(undefined)} onPointerMove={e=>{
        const rect=e.currentTarget.getBoundingClientRect()
        setHover(Math.round((e.clientX-rect.left)/rect.width*(rows.length-1)))
      }}>
      <defs><linearGradient id="area" x2="0" y2="1"><stop stopColor="#00aeff" stopOpacity=".45"/><stop offset="1" stopColor="#008aff" stopOpacity=".04"/></linearGradient></defs>
      {[12,51,90,129,168].map(y=><path key={y} d={'M0 '+y+'h1000'} stroke="#35547b" strokeDasharray="3 4"/>)}
      <polygon points={'0,180 '+line+' 1000,180'} fill="url(#area)"/>
      <polyline points={line} stroke="var(--cyan)" fill="none" strokeWidth="3" vectorEffect="non-scaling-stroke"/>
      {coords.map(([x,y],i)=>i===(hover??coords.length-1)&&<circle key={i} cx={x} cy={y} r="5" fill="white" stroke="#00bdff" strokeWidth="2"/>)}
    </svg><div className="spread muted"><span>{day(rows[0].quoted_at)}</span><span>{day(rows.at(-1)?.quoted_at)}</span></div></>:
      <p className="empty">Se necesitan dos precios del mismo activo y moneda en el período.</p>}
    <div className="period">{[1,3,6,12,0].map(n=><button key={n} aria-pressed={months===n} onClick={()=>{setMonths(n);setHover(undefined)}}>{n===12?'1A':n?n+'M':'Todo'}</button>)}</div>
  </section>
}

function Icon({name}:{name:Page}){
  return <svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true">
    <path d={icons[name]} stroke="currentColor" strokeLinejoin="round" strokeLinecap="round"
      strokeWidth={name==='more'?4:1.8} fill="none"/>
  </svg>
}

function Brand(){
  return <strong className="logo">
    <svg width="34" height="32" viewBox="0 0 34 32" aria-hidden="true">
      <path fill="#008cff" d="M3 7 25 1q3-1 3 4H13L3 7ZM1 12q0-4 4-4h23q4 0 4 4v14q0 4-4 4H5q-4 0-4-4Z"/>
      <circle cx="26" cy="19" r="3" fill="#031128"/>
    </svg>oh-my-wallet
  </strong>
}

type ViewProps = {v:Portfolio; data:Data; unit:string}
function amount(v:Portfolio,unit:string,value:bigint|null){
  return value===null?'Sin datos':unit+' '+formatValue(value,v.scale)
}

function Distribution({v,unit,platforms}:{v:Portfolio;unit:string;platforms?:Row[]}){
  const groups=platforms?v.platforms:v.classes
  return <div className="distribution">
    {groups.map(g=><div key={g.key} className="group">
      <strong><i style={{background:g.color}}/>{platforms?nameOf(platforms,Number(g.key)):g.label}</strong>
      <span>{amount(v,unit,g.value)}</span>
      <b>{g.weight===null?'—':g.weight.toLocaleString('es-AR')+' %'}
        {g.weight!==null&&<span className="rail"><span style={{width:g.weight+'%',background:g.color}}/></span>}
      </b>
    </div>)}
    {!groups.length&&<p>Todavía no hay posiciones abiertas.</p>}
  </div>
}

function Positions({v,data,unit}:ViewProps){
  const [platforms,setPlatforms]=useState(false)
  let end=0
  const stops=v.classes.map(g=>{
    const start=end
    end+=g.weight??0
    return g.color+' '+start+'% '+end+'%'
  })
  return <>
    <div className="hero"><div>Total invertido<h2>{amount(v,unit,v.total)}</h2></div></div>
    <section className="allocation">
      {v.total!==null&&v.total>0n?<div className="ring" role="img" aria-label="Composición por clase de activo"
        style={{background:'conic-gradient('+stops.join(',')+')'}}>
        <div><b>{unit}</b><strong>{formatValue(v.total,v.scale)}</strong><small>Total invertido</small></div>
      </div>:<p>{v.total===null?'Composición pendiente de valuación.':'Sin valor invertido para distribuir.'}</p>}
      <Distribution v={v} unit={unit}/>
    </section>
    {v.positions.length>0&&<section>
      <div className="tabs">
        <button aria-pressed={!platforms} onClick={()=>setPlatforms(false)}>Posiciones</button>
        <button aria-pressed={platforms} onClick={()=>setPlatforms(true)}>Plataformas</button>
      </div>
      {platforms?<Distribution v={v} unit={unit} platforms={data.platforms}/>:v.positions.map(p=>
        <details key={p.platform_id+'-'+p.asset_id}>
          <summary className="position">
            <strong>{nameOf(data.assets,p.asset_id)}<small>{nameOf(data.platforms,p.platform_id)}</small></strong>
            <span>{kinds[p.kind]}<small>Cantidad · {p.quantity}</small></span>
            <span>Costo medio<small>{p.cost_currency} {money(p.average_cost)}</small></span>
            <b>{amount(v,unit,p.value)}<small>{p.weight===null?'—':p.weight.toLocaleString('es-AR')+' %'}</small></b>
          </summary>
          <div className="sales">
            {p.sales.length?[...p.sales].reverse().map((s,i)=><div className="spread" key={i}>
              <span>{day(s.executed_at)}</span><span>Vendidas {s.quantity}</span><span>Quedan {s.remaining}</span>
            </div>):<small>Sin ventas registradas.</small>}
          </div>
        </details>)}
    </section>}
  </>
}

type Actions = {edit:(row:Row)=>void; remove:(row:Row)=>void}
function Controls({row,edit,remove}:Actions&{row:Row}){
  return <div className="controls">
    <button onClick={()=>edit(row)}>Editar</button>
    <button onClick={()=>remove(row)}>Eliminar</button>
  </div>
}

function Movements({data,...actions}:Actions&{data:Data}){
  const [query,setQuery]=useState('')
  const [kind,setKind]=useState('')
  const [account,setAccount]=useState('')
  const [month,setMonth]=useState('')
  const groups=new Map<string,Row[]>()
  for(const row of data.transactions){
    const date=day(row.executed_at)
    const text=[nameOf(data.assets,row.asset_id),nameOf(data.platforms,row.platform_id),kinds[String(row.kind)]].join(' ')
    if(!text.toLowerCase().includes(query.trim().toLowerCase()))continue
    if(kind&&row.kind!==kind||account&&String(row.platform_id)!==account)continue
    if(month&&!localTime(String(row.executed_at)).startsWith(month))continue
    if(!groups.has(date))groups.set(date,[])
    groups.get(date)!.push(row)
  }
  return <section>
    <div className="filters">
      <input type="search" aria-label="Buscar movimientos" placeholder="Buscar movimientos" value={query} onChange={e=>setQuery(e.target.value)}/>
      <select aria-label="Tipo" value={kind} onChange={e=>setKind(e.target.value)}>
        <option value="">Todos los tipos</option>
        {[...new Set(data.transactions.map(t=>String(t.kind)))].map(k=><option key={k} value={k}>{kinds[k]}</option>)}
      </select>
      <select aria-label="Cuenta" value={account} onChange={e=>setAccount(e.target.value)}>
        <option value="">Todas las cuentas</option>
        {data.platforms.map(p=><option key={p.id} value={p.id}>{String(p.name)}</option>)}
      </select>
      <select aria-label="Mes" value={month} onChange={e=>setMonth(e.target.value)}>
        <option value="">Todos los meses</option>
        {[...new Set(data.transactions.map(t=>localTime(String(t.executed_at)).slice(0,7)))].map(m=>
          <option key={m} value={m}>{new Date(m+'-01T12:00').toLocaleDateString('es-AR',{month:'long',year:'numeric'})}</option>)}
      </select>
    </div>
    {!groups.size&&<p>No hay movimientos para mostrar.</p>}
    {[...groups].map(([date,rows])=><section className="day" key={date}>
      <h2>{date}</h2>
      {rows.map(r=>{
        const trade=r.kind==='buy'||r.kind==='sell'
        const signed=movement(r)
        return <details key={r.id}>
          <summary><span className="badge"><Icon name={trade?'portfolio':'transactions'}/></span>
            <strong>{kinds[String(r.kind)]}{trade?' de '+nameOf(data.assets,r.asset_id):''}
              <small>{nameOf(data.platforms,r.platform_id)}</small>
            </strong>
            <b className={signed.startsWith('+')?'credit':''}>{signed}</b>
          </summary>
          <div className="spread detail">
            <span>{String(r.quantity)} × {String(r.currency)} {String(r.price)}
              {trade&&<small>Operación de inversión sin cambio automático de caja</small>}</span>
            <Controls row={r} {...actions}/>
          </div>
        </details>
      })}
    </section>)}
  </section>
}

function Catalog({resource,data,...actions}:Actions&{resource:Resource;data:Data}){
  const keys=fields[resource].filter(k=>!['account_ref','underlying'].includes(k))
  return <section>
    {!data[resource].length&&<p>Todavía no hay {titles[resource].toLowerCase()}.</p>}
    {data[resource].map(row=><article className="catalog" key={row.id}>
      {keys.map(k=><div key={k}><small>{labels[k]}</small>
        {k==='asset_id'?nameOf(data.assets,row[k]):k==='kind'?kinds[String(row[k])]:
          k.endsWith('_at')?day(row[k]):String(row[k]||'—')}
      </div>)}
      <Controls row={row} {...actions}/>
    </article>)}
  </section>
}

function Editor({resource,data,row,close,save}:{resource:Resource,data:Data,row?:Row,close:()=>void,save:(body:object)=>Promise<void>}) {
  const ref=useRef<HTMLDialogElement>(null)
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const [preview,setPreview]=useState('')
  const [kind,setKind]=useState(String(row?.kind??(resource==='assets'?'stock':'buy')))
  useEffect(()=>{ref.current?.showModal()},[])
  const choices:Record<string,string[]>={
    currency:['ARS','USD'],base_currency:['ARS','USD'],
    kind:resource==='platforms'?['broker_local','broker_intl','exchange_crypto','bank','wallet']:
      resource==='assets'?['stock','cedear','bond','fund','crypto','cash']:['buy','sell','deposit','withdraw','coupon','dividend','fee']
  }
  return <dialog ref={ref} onCancel={close} aria-label={titles[resource]}>
    <form className={resource==="transactions"?"transaction":undefined} onChange={e=>{
      if(resource!=='transactions')return
      const form=new FormData(e.currentTarget)
      const [q,p]=['quantity','price'].map(k=>String(form.get(k)).replace(',','.'))
      setPreview([q,p].every(v=>/^\d+(\.\d+)?$/.test(v))?String(form.get('currency'))+' '+money(product(q,p)):'')
    }} onSubmit={async e=>{
      e.preventDefault()
      if(busy)return
      setBusy(true)
      try{await save(payload(resource,new FormData(e.currentTarget),row))}
      catch(e){setError(String(e));setBusy(false)}
    }}>
      <div className="spread"><h2>{resource==='transactions' ?
        (row?'Editar ':'Registrar ')+(kind==='buy'?'compra de activo':kind==='sell'?'venta de activo':kinds[kind].toLowerCase())
        : titles[resource]+' · '+(row?'Editar':'Alta')}</h2><button type="button" onClick={close} aria-label="Cerrar">×</button></div>
      {resource==='transactions'&&<small>{['buy','sell'].includes(kind)?'Esta operación modifica la tenencia. El saldo de caja se registra por separado.':'Importe = cantidad × precio unitario. Para un monto directo usá cantidad 1.'}</small>}
      {fields[resource].map(key=>{
        if(['cedear_ratio','underlying'].includes(key)&&kind!=='cedear')return null
        const linked=key==='asset_id'?data.assets:key==='platform_id'?data.platforms:null
        const date=key.endsWith('_at')
        const numeric=['quantity','price','cedear_ratio'].includes(key)
        const value=String(row?.[key]??'')
        return <label key={key} className={key==="quantity"||key==="price"?"pair":undefined}>{labels[key]}
          {linked?<select name={key} required defaultValue={value}>
            <option value="">{linked.length?'Elegir…':'Primero creá el registro'}</option>
            {linked.map(r=><option key={r.id} value={r.id}>{nameOf(linked,r.id)} · {String(r.currency??r.base_currency)} · {kinds[String(r.kind)]}</option>)}
          </select>:choices[key]?<select name={key} defaultValue={value||choices[key][0]} onChange={e=>key==='kind'&&setKind(e.target.value)}>
            {choices[key].map(v=><option key={v} value={v}>{v==='buy'?'Compra de activo':v==='sell'?'Venta de activo':kinds[v]??v}</option>)}</select>:
          <input name={key} type={date?'datetime-local':'text'} step={date?1:undefined} inputMode={numeric?'decimal':undefined}
            pattern={numeric?'[0-9]+([.,][0-9]+)?':undefined}
            required={!['underlying','country','account_ref','notes'].includes(key)}
            defaultValue={date?localTime(value||new Date().toISOString()):value}/>}
        </label>
      })}
      {preview&&<strong>Importe · {preview}</strong>}
      {error&&<p role="alert">{error}</p>}<button className="primary" disabled={busy}>Guardar</button>
    </form>
  </dialog>
}

function App(){
  const [data,setData]=useState<Data>({assets:[],prices:[],platforms:[],transactions:[]})
  const [b,setBalance]=useState<Balance>()
  const [page,setPage]=useState<Page>('home')
  const [editing,setEditing]=useState<{resource:Resource;row?:Row}>()
  const [error,setError]=useState('')
  const [loading,setLoading]=useState(true)
  const [fx,setFx]=useState('mep')
  const [unit,setUnit]=useState('USD')
  const [light,setLight]=useState(false)
  const [advanced,setAdvanced]=useState(true)
  async function load(){
    setLoading(true);setError('')
    try{
      const lists=await Promise.all(resources.map(r=>api(r)))
      setData(Object.fromEntries(resources.map((r,i)=>[r,lists[i]])) as Data)
      setBalance(await api('balance'))
    }catch(e){setBalance(undefined);setError(String(e))}
    finally{setLoading(false)}
  }
  useEffect(()=>{void load()},[])
  function open(resource:Resource,row?:Row){
    if(!row && (resource==='transactions'||resource==='prices')){
      if(resource==='transactions'&&!data.platforms.length){setPage('platforms');setEditing({resource:'platforms'});return}
      if(!data.assets.length){setPage('assets');setEditing({resource:'assets'});return}
    }
    setEditing({resource,row})
  }
  const quote=b?.fx[fx]
  const v=b&&portfolio(b,data.assets,unit,fx)
  const resource=resources.find(r=>r===page)
  const add=resource??'transactions'
  const action=add==='transactions'&&!data.platforms.length?'Crear plataforma':
    (add==='transactions'||add==='prices')&&!data.assets.length?'Crear activo':
    resource?{assets:'Crear activo',platforms:'Crear plataforma',transactions:'Registrar movimiento',prices:'Cargar precio'}[resource]:'Comprar activo'
  function go(p:Page){
    setPage(p)
    window.scrollTo(0,0)
  }
  const actions={
    edit:(row:Row)=>resource&&open(resource,row),
    remove:async(row:Row)=>{
      if(!resource||!confirm('¿Eliminar este registro de '+titles[resource]+'?'))return
      try{await api(resource+'/'+row.id,'DELETE');await load()}catch(e){setError(String(e))}
    }
  }
  const summary=page==='home'||page==='portfolio'
  const navButton=(p:Page,label:string=pages[p])=>{
    const current=p===page || p==='more'&&!summary&&page!=='analysis' ||
      p==='settings'&&resource&&resource!=='transactions'
    return <button key={p} aria-current={current?'page':undefined} onClick={()=>go(p)}>
      <Icon name={p}/>{label}
    </button>
  }
  const theme=<button className="theme" onClick={()=>setLight(!light)}>{light?'☾ Modo oscuro':'☼ Modo claro'}</button>
  const create=<button className="primary add" onClick={()=>open(add)} disabled={loading}>＋ {action}</button>
  const currency=<div className="currency">
    <select aria-label="Moneda" value={unit} onChange={e=>setUnit(e.target.value)}><option>USD</option><option>ARS</option></select>
    <select aria-label="Dólar" value={fx} onChange={e=>setFx(e.target.value)}>
      {Object.keys(dollars).map(k=><option key={k} value={k}>{dollars[k]}</option>)}
    </select>
  </div>
  const missing=v?.positions.filter(p=>!p.price)??[]
  return <div className={light?'app light':'app'}>
    <nav className="desktop" aria-label="Principal">
      <Brand/>{navButton('home')}{navButton('portfolio')}{navButton('transactions')}{navButton('analysis')}
      {theme}{navButton('settings')}
    </nav>
    <nav className="mobile" aria-label="Principal">
      {navButton('home','Inicio')}{navButton('portfolio','Cartera')}{navButton('analysis')}{navButton('more')}
    </nav>
    <main>
      <div className="mobile top"><Brand/>{summary&&currency}</div>
      <header>
        {resource&&resource!=='transactions'&&<button aria-label="Volver a configuración" onClick={()=>go('settings')}>←</button>}
        <h1>{pages[page]}</h1>
        {page==='home'&&<button className="desktop" onClick={()=>setAdvanced(!advanced)}>{advanced?'Vista avanzada':'Vista simple'}</button>}
        {summary&&<div className="desktop">{currency}</div>}
        {(resource||summary)&&<div className={summary?'desktop':''}>{create}</div>}
      </header>
      {error&&<p role="alert">{error} <button onClick={load}>Reintentar</button></p>}
      {loading?<p role="status">Actualizando…</p>:resource?(
        resource==='transactions'?<Movements data={data} {...actions}/>:<Catalog resource={resource} data={data} {...actions}/>
      ):page==='more'||page==='settings'?<section className="menu">
        {page==='more'?<>{navButton('transactions')}{navButton('settings')}</>:<>
          {navButton('platforms')}{navButton('assets')}{navButton('prices')}
          {theme}{currency}
        </>}
      </section>:b&&v&&<>
        {summary&&<>
          <div className="date">{today()}</div>
          {missing.length>0&&<button className="warning" onClick={()=>go('prices')}>
            Faltan precios de {[...new Set(missing.map(m=>nameOf(data.assets,m.asset_id)))].join(', ')} · Cargar precios
          </button>}
          {!quote&&<p role="status">Sin cotización de dólar {dollars[fx]}. Solo se muestran los importes calculables.</p>}
        </>}
        {page==='portfolio'&&<Positions data={data} v={v} unit={unit}/>}
        {page==='home'&&<>
          <div className="hero">
            <div>Patrimonio total<h2>{b.totals[fx][unit.toLowerCase()]===null?'Sin datos':unit+' '+money(b.totals[fx][unit.toLowerCase()])}</h2></div>
            <div className="fx">Dólar {dollars[fx]}<strong>{quote?'$ '+money(quote.sell):'Sin datos'}</strong>
              {quote&&<small>Venta · {quote.source}<span className="desktop"> · {day(quote.quoted_at)}</span></small>}
            </div>
          </div>
          <div className="breakdown">
            <span>Inversiones <b>{amount(v,unit,v.total)}</b></span>
            <span>Saldo líquido <b>{amount(v,unit,v.cash)}</b></span>
          </div>
          {advanced&&<Chart data={data}/>}
          <div className="columns">
            <section className="desktop">
              <h2>Inversiones</h2>
              <Distribution v={v} unit={unit}/>
              <button className="link" onClick={()=>go('portfolio')}>Ver posiciones →</button>
            </section>
            <aside>
              <h2>Saldo líquido</h2><strong>{amount(v,unit,v.cash)}</strong>
              {b.cash.map(c=><div className="cash spread" key={c.platform_id+c.currency}>
                <span>{nameOf(data.platforms,c.platform_id)}</span><b>{c.currency} {money(c.amount)}</b>
              </div>)}
              {!b.cash.length&&<small>Sin movimientos de caja.</small>}
            </aside>
          </div>
        </>}
        {summary&&<div className="mobile cta">{create}</div>}
        {page==='analysis'&&<>
          <Chart data={data}/>
          <section className="rates">
            <h2>Balance por dólar</h2>
            {Object.entries(b.totals).map(([k,t])=><div key={k}>
              <strong>{dollars[k]}<small>{b.fx[k]?'Venta $ '+money(b.fx[k].sell):'Sin cotización'}</small></strong>
              <span>ARS {money(t.ars)}</span><span>USD {money(t.usd)}</span>
            </div>)}
          </section>
        </>}
      </>}
    </main>
    {editing&&<Editor {...editing} data={data} close={()=>setEditing(undefined)} save={async body=>{
      const {resource,row}=editing
      await api(resource+(row?'/'+row.id:''),row?'PUT':'POST',body)
      setEditing(undefined);await load()
    }}/>}
  </div>
}
createRoot(document.getElementById('root')!).render(<App/>)
