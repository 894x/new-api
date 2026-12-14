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

export const MAX_FRIEND_LINKS = 12
export const MAX_FRIEND_ICON_BYTES = 256 * 1024

function validURL(value: string, image = false): boolean {
  if (
    !/^https?:\/\/[^/?#]/i.test(value) ||
    /[\s\\\p{Cc}]/u.test(value) ||
    [...value].length > 2048
  ) {
    return false
  }
  try {
    const url = new URL(value)
    return (
      (!image || url.protocol === 'https:') && !url.username && !url.password
    )
  } catch {
    return false
  }
}

export function isUploadedIcon(value: string): boolean {
  return (
    /^data:image\/(png|jpeg|webp);base64,[A-Za-z0-9+/]+={0,2}$/.test(value) &&
    value.length <= Math.ceil(MAX_FRIEND_ICON_BYTES / 3) * 4 + 23
  )
}

export function validIconSource(value: string): boolean {
  return isUploadedIcon(value) || validURL(value, true)
}

const linkFields = z.object({
  tooltip: z
    .string()
    .trim()
    .refine(
      (value) => !!value && [...value].length <= 80 && !/\p{Cc}/u.test(value),
      'Enter a tooltip of 1–80 characters.'
    ),
  url: z
    .string()
    .trim()
    .refine((value) => validURL(value), 'Enter a valid HTTP or HTTPS URL.'),
})

export const friendLinkForm = z.object({
  links: z
    .array(
      linkFields.extend({
        icon_url: z
          .string()
          .trim()
          .refine(
            validIconSource,
            'Upload an icon or enter an HTTPS image URL.'
          ),
      })
    )
    .max(MAX_FRIEND_LINKS),
})

export type FriendLink = z.infer<typeof friendLinkForm>['links'][number]

export const publicFriendLinks = z
  .array(
    linkFields.extend({
      icon_url: z
        .string()
        .refine(
          (value) =>
            /^\/api\/friend-icons\/[a-f0-9]{64}$/.test(value) ||
            validURL(value, true)
        ),
    })
  )
  .max(MAX_FRIEND_LINKS)
