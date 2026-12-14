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
import { resolve } from 'node:path'
import { render, screen } from '@testing-library/react'
import { useForm } from 'react-hook-form'
import { describe, expect, it } from 'vitest'

import { Button } from '../button'
import { Form, FormControl, FormField, FormItem, FormLabel } from '../form'
import { Input } from '../input'
import { Select, SelectTrigger, SelectValue } from '../select'
import { Switch } from '../switch'
import { Textarea } from '../textarea'

function SampleForm() {
  const form = useForm({
    defaultValues: {
      keywords: 'test_sensitive',
      name: 'demo',
      mode: 'strict',
      enabled: true,
    },
  })

  return (
    <Form {...form}>
      <form>
        <FormField
          control={form.control}
          name='keywords'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Blocked keywords</FormLabel>
              <FormControl>
                <Textarea {...field} />
              </FormControl>
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='name'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Name</FormLabel>
              <FormControl>
                <Input {...field} />
              </FormControl>
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='mode'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Mode</FormLabel>
              <Select value={field.value} onValueChange={field.onChange}>
                <FormControl>
                  <SelectTrigger aria-label='Mode'>
                    <SelectValue />
                  </SelectTrigger>
                </FormControl>
              </Select>
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='enabled'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Enabled</FormLabel>
              <FormControl>
                <Switch
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='name'
          render={() => (
            <FormItem>
              <FormControl>
                <Button type='button' variant='outline'>
                  Choose option
                </Button>
              </FormControl>
            </FormItem>
          )}
        />
      </form>
    </Form>
  )
}

describe('FormControl slot preservation & borderless form coverage', () => {
  it('preserves child data-slot attributes when wrapped in FormControl', () => {
    render(<SampleForm />)

    const textarea = screen.getByLabelText('Blocked keywords')
    const input = screen.getByLabelText('Name')
    const selectTrigger = screen.getByRole('combobox', { name: 'Mode' })
    const toggleSwitch = screen.getByRole('switch', { name: 'Enabled' })
    const outlineButton = screen.getByRole('button', { name: 'Choose option' })

    expect(textarea.getAttribute('data-slot')).toBe('textarea')
    expect(textarea.hasAttribute('data-form-control')).toBe(true)

    expect(input.getAttribute('data-slot')).toBe('input')
    expect(input.hasAttribute('data-form-control')).toBe(true)

    expect(selectTrigger.getAttribute('data-slot')).toBe('select-trigger')
    expect(selectTrigger.hasAttribute('data-form-control')).toBe(true)

    expect(toggleSwitch.getAttribute('data-slot')).toBe('switch')
    expect(toggleSwitch.hasAttribute('data-form-control')).toBe(true)

    expect(outlineButton.getAttribute('data-slot')).toBe('button')
    expect(outlineButton.getAttribute('data-variant')).toBe('outline')
    expect(outlineButton.hasAttribute('data-form-control')).toBe(true)
  })

  it('covers all console form controls and drawer portals in console-borderless.css', () => {
    const cssPath = resolve(
      process.cwd(),
      'src/styles/console-borderless.css'
    )
    const css = readFileSync(cssPath, 'utf8')

    for (const selector of [
      "[data-slot='input']:not([data-slot='input-group-control'])",
      "[data-slot='textarea']:not([data-slot='input-group-control'])",
      "[data-slot='select-trigger']",
      "[data-slot='native-select']",
      "[data-slot='input-group']",
      "[data-slot='combobox-chips']",
      "[data-slot='tag-input']",
      "[data-slot='json-code-editor']",
      "[data-slot='numeric-spinner']",
      "[data-slot='input-otp-slot']",
      "[data-slot='drawer-content']",
    ]) {
      expect(css).toContain(selector)
    }
  })
})
