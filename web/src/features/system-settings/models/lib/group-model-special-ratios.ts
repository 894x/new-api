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
import { z } from 'zod'

const identifierSchema = z
  .string()
  .min(1)
  .refine((value) => value === value.trim() && value !== '__proto__')
export const billingGroupModelRatiosSchema = z.record(
  identifierSchema,
  z.record(
    identifierSchema.refine(
      (value) => new TextEncoder().encode(value).length <= 255
    ),
    z.number().finite().min(0)
  )
)
export const groupModelSpecialRatiosSchema = z.record(
  identifierSchema,
  billingGroupModelRatiosSchema
)
export type BillingGroupModelRatios = z.infer<
  typeof billingGroupModelRatiosSchema
>

export const fixedModelPriceSchema = z.object({
  unit: z.enum(['request', 'second', 'image']),
  price: z.number().finite().nonnegative(),
  tiers: z
    .array(
      z.object({
        when: z.record(identifierSchema, z.string().min(1)),
        price: z.number().finite().nonnegative(),
      })
    )
    .optional(),
})

export const customerFixedPricesSchema = z.record(
  identifierSchema.refine(
    (name) => new TextEncoder().encode(name).length <= 255
  ),
  fixedModelPriceSchema
    .extend({ price: fixedModelPriceSchema.shape.price.nullish() })
    .refine((price) => price.price != null || !!price.tiers?.length)
)
