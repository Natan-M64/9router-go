import assert from 'node:assert/strict'
import { test } from 'node:test'
import { mergeOrder } from './orderList'

test('mergeOrder keeps off-page ids in their slots', () => {
  // Three providers are visible; the saved order also holds two that a filter
  // currently hides. Moving the last visible one up must not drop the hidden.
  const stored = ['a', 'x', 'b', 'y', 'c']
  assert.deepEqual(mergeOrder(stored, ['c', 'a', 'b']), ['c', 'x', 'a', 'y', 'b'])
})

test('mergeOrder appends ids the stored order does not know', () => {
  assert.deepEqual(mergeOrder(['a'], ['a', 'b']), ['a', 'b'])
})

test('mergeOrder is a no-op when the visible order already matches', () => {
  assert.deepEqual(mergeOrder(['a', 'x', 'b'], ['a', 'b']), ['a', 'x', 'b'])
})
