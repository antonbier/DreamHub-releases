import { describe, expect, it } from 'vitest'
import { planRows } from './planRows'

const time = (s: number) => `t${s}`
const label = (k: string) => k.toUpperCase()

describe('planRows', () => {
  it('shows both paths of a rename, before then after (RENAME_PLAN.md, R8)', () => {
    const rows = planRows({ type: 'recording.rename', before: '/media/hdd/movie/20231012 2015 - RTL - Bones.ts', after: '/media/hdd/movie/Bones - S03E08.ts' }, time, label)
    expect(rows).toEqual([
      { key: 'BEFORE', value: '/media/hdd/movie/20231012 2015 - RTL - Bones.ts' },
      { key: 'AFTER', value: '/media/hdd/movie/Bones - S03E08.ts' },
    ])
  })

  it('shows a lone value, and the fields of an object with times as clock times', () => {
    expect(planRows({ type: 'folder.create', after: '/media/hdd/movie/Bones' }, time, label)).toEqual([{ key: '', value: '/media/hdd/movie/Bones' }])
    expect(planRows({ type: 'timer.create', after: { name: 'Film', begin: 100, serviceReference: '1:0' } }, time, label)).toEqual([
      { key: 'NAME', value: 'Film' },
      { key: 'BEGIN', value: 't100' },
    ])
  })
})
