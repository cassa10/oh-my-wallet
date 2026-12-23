import test from 'node:test'
import assert from 'node:assert/strict'
import { portfolio, movement, formatValue } from './portfolio.ts'
import type { Balance, Row } from './model.ts'

const assets = [{id:1,kind:'stock'}, {id:2,kind:'bond'}]
const holding = (id:number, price:string, currency:string) => ({
  asset_id:id, platform_id:id, price:{price,currency}, quantity:'1', average_cost:null, cost_currency:'', sales:[]
})
const balance:Balance = {
  positions:[holding(1,'2','USD'),holding(2,'3000','ARS')],
  cash:[{platform_id:1,amount:'25',currency:'USD'}],
  fx:{mep:{buy:'1000',sell:'1250',source:'mock',quoted_at:''}}, missing:[], totals:{}
}

test('agrupa en una moneda sin incluir caja, respeta compra y venta',()=>{
  const ars = portfolio(balance,assets,'ARS','mep')
  assert.equal(formatValue(ars.total,ars.scale),'5.000,00')
  assert.equal(ars.classes[0].label,'Bonos')
  assert.equal(ars.classes[0].weight,60)
  assert.deepEqual(ars.positions.map(p=>p.weight),[40,60])
  const usd = portfolio(balance,assets,'USD','mep')
  assert.equal(formatValue(usd.total,usd.scale),'4,40')
  assert.equal(formatValue(usd.cash,usd.scale),'25,00')
  assert.equal(usd.platforms.length,2)
})
test('cotización y precio ausentes no generan porcentajes ni totales parciales',()=>{
  const missing=portfolio(balance,assets,'USD','ccl')
  assert.equal(missing.total,null)
  assert.ok(missing.classes.every(c=>c.weight===null))
  assert.ok(missing.positions.every(p=>p.weight===null))
  assert.equal(formatValue(missing.cash,missing.scale),'25,00')
  const b={...balance, positions:[balance.positions[0],{...balance.positions[1],price:null}]}
  assert.equal(portfolio(b,assets,'ARS','mep').total,null)
})
test('cartera vacía, cero y precisión antes de redondear',()=>{
  for (const positions of [[],[holding(1,'0','USD')]]) {
    const v=portfolio({...balance,positions},assets,'USD','mep')
    assert.equal(v.total,0n)
    assert.ok(v.classes.every(c=>c.weight===null))
    assert.ok(v.positions.every(p=>p.weight===null))
  }
  const v=portfolio({...balance,positions:[holding(1,'0.004','USD'),holding(1,'0.004','USD')]},assets,'USD','mep')
  assert.equal(formatValue(v.total,v.scale),'0,01')
  assert.equal(v.classes.length,1)
})
test('el signo del importe no convierte operaciones bursátiles en movimientos de caja',()=>{
  for(const kind of ['buy','sell','deposit','withdraw','fee','dividend','coupon']){
    const row:Row={id:1,kind,quantity:'1.5',price:'2',currency:'USD'}
    assert.equal(movement(row),(['buy','withdraw','fee'].includes(kind)?'−':'+')+'USD 3,00')
  }
})
