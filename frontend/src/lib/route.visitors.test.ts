// #257: the third place, #/visitors (spec section 2).
import { describe, expect, it } from 'vitest'
import { parseRoute } from './route'

describe('parseRoute: the visitors page', () => {
  it('#/visitors is the visitors route', () => {
    expect(parseRoute('#/visitors')).toEqual({ name: 'visitors' })
  })
  it('a deeper or lookalike path is still the cage', () => {
    expect(parseRoute('#/visitors/203.0.113.9')).toEqual({ name: 'cage' })
    expect(parseRoute('#/visitor')).toEqual({ name: 'cage' })
  })
})
