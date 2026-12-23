import { money, product, type Balance, type Row } from './model.ts'

export const categories: Record<string, { label: string; color: string }> = {
  cedear: { label:'CEDEARs', color:'#009bff' },
  bond: { label:'Bonos', color:'#936bff' },
  stock: { label:'Acciones', color:'#0fd6c2' },
  crypto: { label:'Cripto', color:'#ffb23c' },
  fund: { label:'Fondos', color:'#ea70c3' },
  cash: { label:'Efectivo', color:'#9bb9d6' }
}

export function movement(row: Row) {
  const sign = ['buy','withdraw','fee'].includes(String(row.kind)) ? '−' : '+'
  return sign + row.currency + ' ' + money(product(String(row.quantity), String(row.price)))
}

// A common denominator keeps both native and converted amounts exact until display.
const decimals = (s:string) => s.split('.')[1]?.length ?? 0
const digits = (s:string) => BigInt(s.replace('.',''))
type Amount = bigint | null

export function formatValue(value:Amount, scale:bigint) {
  if (value === null) return 'Sin datos'
  const cents = ((value < 0n ? -value : value)*100n + scale/2n)/scale
  return (value < 0n && cents ? '−' : '') + (cents/100n).toLocaleString('es-AR') +
    ',' + String(cents%100n).padStart(2,'0')
}

function sum(items: Amount[]): Amount {
  return items.reduce<Amount>((a,b) => a === null || b === null ? null : a+b, 0n)
}

function percent(value:Amount, total:Amount) {
  return total && value!==null ? Number((value*10000n + total/2n)/total)/100 : null
}

export function portfolio(b:Balance, assets:Row[], unit:string, fx:string) {
  const rate = unit === 'ARS' ? b.fx[fx]?.buy : b.fx[fx]?.sell
  const prices = b.positions.map(p => p.price && product(p.quantity,p.price.price))
  const precision = [...prices, ...b.cash.map(c=>c.amount)]
    .reduce<number>((n,s)=>Math.max(n,decimals(s ?? '0')),0)
  const factor = 10n**BigInt(decimals(rate ?? '1'))
  const numerator = unit === 'ARS' ? digits(rate ?? '1') : factor
  const denominator = unit === 'ARS' ? factor : digits(rate ?? '1')
  const scale = 10n**BigInt(precision)*denominator
  function convert(value:string, currency:string) {
    const amount = digits(value)*10n**BigInt(precision-decimals(value))
    if (currency === unit || !amount) return amount*denominator
    return rate ? amount*numerator : null
  }
  const catalog = new Map(assets.map(asset=>[asset.id,asset]))
  const positions = b.positions.map((p,i)=>({
    ...p, kind:String(catalog.get(p.asset_id)?.kind ?? 'unknown'),
    value:p.price ? convert(prices[i]!,p.price.currency) : null
  }))
  const total = sum(positions.map(p=>p.value))
  const cash = sum(b.cash.map(c=>convert(c.amount,c.currency)))
  const withWeight = positions.map(p=>({...p, weight:percent(p.value,total)}))
  function group(by:'kind'|'platform_id') {
    const groups = new Map<string,Amount[]>()
    for (const p of positions) {
      const key = String(p[by])
      if (!groups.has(key)) groups.set(key,[])
      groups.get(key)!.push(p.value)
    }
    return [...groups].map(([key,values])=>{
      const value = sum(values)
      const category = by==='kind' ? categories[key] : undefined
      return {
        key, label:category?.label ?? 'Otros', color:category?.color ?? '#85a5cc', value,
        weight:percent(value,total)
      }
    }).sort((a,b)=>a.value===b.value ? 0 : (a.value??-1n)>(b.value??-1n) ? -1 : 1)
  }
  return { total, cash, scale, positions:withWeight, classes:group('kind'), platforms:group('platform_id') }
}

export type Portfolio = ReturnType<typeof portfolio>
