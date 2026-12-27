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
import type { TFunction } from 'i18next'
import { z } from 'zod'

export const splitValues = (value: string) => [
  ...new Set(
    value
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
  ),
]

export function hookSchema(t: TFunction, editing: boolean) {
  return z
    .object({
      name: z.string().trim().min(1, t('Required')).max(128),
      url: z
        .string()
        .trim()
        .refine(
          (s) => (editing && !s) || (/^https:\/\//i.test(s) && URL.canParse(s)),
          t('Enter a reachable public HTTPS URL')
        ),
      enabled: z.boolean(),
      errors: z.boolean(),
      topups: z.boolean(),
      channels: z.string(),
      models: z.string(),
      codes: z.string(),
      providers: z.array(z.string()),
    })
    .refine(
      (v) =>
        !v.errors ||
        splitValues(v.channels).every(
          (value) =>
            /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value))
        ),
      { path: ['channels'], message: t('Invalid parameters') }
    )
    .refine(
      (v) =>
        !v.errors ||
        splitValues(v.codes).every((value) => /^[1-5]\d{2}$/.test(value)),
      { path: ['codes'], message: t('Invalid parameters') }
    )
    .refine((v) => v.errors || v.topups, {
      message: t('Select at least one event'),
      path: ['errors'],
    })
}
