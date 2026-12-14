/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { readFileSync } from 'node:fs'

import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it } from 'vitest'

const sheet = document.createElement('style')
sheet.textContent = `
  .border { border: 1px solid; }
  ${readFileSync('src/styles/console-borderless.css', 'utf8')}
`

beforeEach(() => {
  document.head.append(sheet)
})

afterEach(() => {
  cleanup()
  sheet.remove()
})

it('removes neutral panel frames in the console and its portaled editors', () => {
  render(
    <>
      <div data-console-shell='borderless'>
        <section className='rounded-lg border p-4'>Settings group</section>
      </div>
      <div data-slot='sheet-content'>
        <div className='border-border/60 rounded-xl border p-3'>Details</div>
      </div>
      <div data-slot='dialog-content'>
        <pre className='bg-muted/30 rounded-md border p-3'>Preview</pre>
      </div>
    </>
  )

  for (const label of ['Settings group', 'Details', 'Preview']) {
    expect(getComputedStyle(screen.getByText(label)).borderTopWidth).toBe('0px')
  }
})

it('preserves public panels, selection cues, drop targets and controls', () => {
  render(
    <>
      <section className='rounded-lg border'>Public panel</section>
      <div data-console-shell='borderless'>
        <div className='border-primary rounded-lg border'>Selected plan</div>
        <div className='rounded-md border border-dashed'>Drop files</div>
        <button type='button' className='rounded-lg border'>
          Action
        </button>
      </div>
    </>
  )

  for (const label of [
    'Public panel',
    'Selected plan',
    'Drop files',
    'Action',
  ]) {
    expect(getComputedStyle(screen.getByText(label)).borderTopWidth).toBe('1px')
  }
})
