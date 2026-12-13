import test from 'node:test'
import assert from 'node:assert/strict'
import { money, product, series, payload, localTime } from './model.ts'

test('conserva precisión, signo y faltantes',()=>{
  assert.equal(money(null),'Sin datos')
  assert.equal(money('-999.995'),'−1.000,00')
  assert.equal(money(product('9007199254740993.1','0.2')),'1.801.439.850.948.198,62')
})
test('separa precios por activo y moneda y ordena empates',()=>{
  const p={asset_id:1,currency:'USD',quoted_at:'2026-12-10'}
  assert.deepEqual(series([{...p,id:2},{...p,id:1},{...p,id:3,currency:'ARS'},{...p,id:4,asset_id:2}],1,'USD').map(p=>p.id),[1,2])
})
test('envía ids numéricos y decimales como texto',()=>{
  const form=new FormData()
  form.set('asset_id','5'); form.set('price','12,345'); form.set('currency','ARS'); form.set('quoted_at','2026-12-13T12:30:00Z')
  assert.deepEqual(payload('prices',form),{asset_id:5,price:'12.345',currency:'ARS',quoted_at:'2026-12-13T12:30:00.000Z'})
})

test('editar un precio sin cambiar el minuto conserva los milisegundos originales',()=>{
  const quoted_at = '2026-12-13T12:30:00.987Z'
  const form = new FormData()
  form.set('quoted_at',localTime(quoted_at).slice(0,16))
  assert.equal(payload('prices',form,{id:1,quoted_at}).quoted_at,quoted_at)
})
