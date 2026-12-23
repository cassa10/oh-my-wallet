export const titles = {
  platforms: 'Plataformas', assets: 'Activos', transactions: 'Movimientos', prices: 'Precios'
}
export type Resource = keyof typeof titles
export type Row = { id: number; [key: string]: string | number | object }
export type Data = Record<Resource, Row[]>
export type Balance = {
  positions: { platform_id: number; asset_id: number; quantity: string; average_cost: string | null;
    cost_currency: string; price: { price: string; currency: string } | null;
    sales: { executed_at: string; quantity: string; remaining: string }[] }[]
  cash: { platform_id: number; currency: string; amount: string }[]
  totals: Record<string, Record<string, string | null>>
  fx: Record<string, { buy: string; sell: string; source: string; quoted_at: string }>
  missing: { type: string; kind?: string; asset_id?: number }[]
}
export const kinds: Record<string, string> = {
  buy:'Compra', sell:'Venta', deposit:'Depósito', withdraw:'Retiro', coupon:'Cupón', dividend:'Dividendo', fee:'Comisión',
  broker_local:'Bróker local', broker_intl:'Bróker internacional', exchange_crypto:'Exchange', bank:'Banco', wallet:'Billetera',
  cedear:'CEDEAR', stock:'Acción', bond:'Bono', fund:'Fondo', crypto:'Cripto', cash:'Efectivo'
}
export const labels: Record<string, string> = {
  platform_id:'Plataforma', asset_id:'Activo', name:'Nombre', kind:'Tipo', country:'País', base_currency:'Moneda base',
  account_ref:'Referencia', ticker:'Ticker', currency:'Moneda', cedear_ratio:'Ratio CEDEAR', underlying:'Subyacente',
  price:'Precio unitario', quantity:'Cantidad', notes:'Notas', executed_at:'Fecha de operación', quoted_at:'Fecha del precio'
}
export const fields: Record<Resource, string[]> = {
  platforms:['name','kind','country','base_currency','account_ref'],
  assets:['ticker','kind','currency','cedear_ratio','underlying'],
  transactions:['kind','platform_id','asset_id','quantity','price','currency','executed_at','notes'],
  prices:['asset_id','price','currency','quoted_at']
}
export function localTime(iso: string) {
  const d = new Date(iso)
  return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,19)
}
export function payload(resource: Resource, form: FormData, original?: Row) {
  const body: Record<string, unknown> = {}
  for (const key of fields[resource]) {
    const value = String(form.get(key) ?? '').trim()
    if (key.endsWith('_at')) {
      const old = original?.[key]
      // datetime-local omite los segundos cuando son cero.
      const timestamp = value.length === 16 ? value + ':00' : value
      body[key] = old && localTime(String(old)) === timestamp ? old : new Date(value).toISOString()
    } else if (key.endsWith('_id')) body[key] = Number(value)
    else if (['price','quantity','cedear_ratio'].includes(key)) body[key] = value.replace(',', '.') || '0'
    else body[key] = value
  }
  return body
}
// Keep currency amounts as decimal strings, including when rounding for display.
export function money(value?: string | null) {
  if (value == null) return 'Sin datos'
  const [whole, fraction=''] = value.replace(/^-/, '').split('.')
  const cents = BigInt(whole)*100n + BigInt((fraction+'00').slice(0,2)) + (fraction[2] >= '5' ? 1n : 0n)
  return (value.startsWith('-') && cents ? '−' : '') + (cents/100n).toLocaleString('es-AR') + ',' + String(cents%100n).padStart(2,'0')
}
export function product(a:string,b:string) {
  const scale = (a.split('.')[1]?.length ?? 0) + (b.split('.')[1]?.length ?? 0)
  const digits = String(BigInt(a.replace('.',''))*BigInt(b.replace('.',''))).padStart(scale+1,'0')
  return scale ? digits.slice(0,-scale)+'.'+digits.slice(-scale) : digits
}
export function series(prices: Row[], id: number, currency: string) {
  return prices.filter(p=>p.asset_id===id && p.currency===currency)
    .sort((a,b)=>Date.parse(String(a.quoted_at))-Date.parse(String(b.quoted_at)) || a.id-b.id)
}

// A 409 names the conflict when the server says why (e.g. oversold position); "conflict" is the generic body.
export function conflictMessage(body?: { error?: string } | null) {
  const msg = body?.error
  return msg && msg !== 'conflict' ? msg : 'El registro está en uso o ya existe.'
}
