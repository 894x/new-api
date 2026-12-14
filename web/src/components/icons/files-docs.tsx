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
import { StudioSvg } from './studio-svg'
import { STUDIO_TINT, type StudioIconProps } from './types'

export function BookOpen(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M3.8 6.4 C6.2 5.4 9.2 5.7 12 7.2 C14.8 5.7 17.8 5.4 20.2 6.4 C20.4 10.3 20.3 14.2 20 18.1 C17.4 17.2 14.6 17.4 12 19 C9.4 17.4 6.6 17.2 4 18.1 C3.7 14.2 3.6 10.3 3.8 6.4 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M12 7.3 C12 11.1 12 15 12 18.9' />
      <path d='M6.8 10.3 C7.9 10.1 8.8 10.2 9.6 10.5' strokeWidth='1.5' />
      <path d='M6.8 13.4 C7.8 13.2 8.7 13.3 9.5 13.6' strokeWidth='1.5' />
      <path d='M14.4 10.5 C15.3 10.2 16.2 10.1 17.2 10.3' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function ClipboardList(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.6 6.6 C5.7 5.4 6.6 4.8 8.2 4.8 L15.8 4.8 C17.4 4.8 18.3 5.4 18.4 6.6 C18.6 10.5 18.6 14.6 18.4 18.5 C18.3 19.7 17.4 20.3 15.8 20.4 L8.2 20.4 C6.6 20.3 5.7 19.7 5.6 18.5 C5.4 14.6 5.4 10.5 5.6 6.6 Z'
        className={STUDIO_TINT.teal}
      />
      <path
        d='M9.2 4.8 C9.2 3.8 9.8 3.3 11 3.3 L13 3.3 C14.2 3.3 14.8 3.8 14.8 4.8 C14.8 5.7 14.2 6.2 13 6.2 L11 6.2 C9.8 6.2 9.2 5.7 9.2 4.8 Z'
        className={STUDIO_TINT.amber}
      />
      <circle cx='8.6' cy='10.6' r='0.85' fill='currentColor' stroke='none' />
      <circle cx='8.6' cy='14.6' r='0.85' fill='currentColor' stroke='none' />
      <path d='M11.2 10.6 C12.8 10.5 14.2 10.5 15.6 10.6' strokeWidth='1.55' />
      <path d='M11.2 14.6 C12.8 14.5 14.2 14.5 15.6 14.6' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function ClipboardPaste(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.2 6.5 C5.3 5.3 6.1 4.7 7.6 4.7 L14.4 4.7 C15.8 4.8 16.5 5.4 16.6 6.6 L16.6 9.5 L12 9.5 C10.6 9.6 9.9 10.3 9.8 11.7 L9.8 19.6 L7.6 19.6 C6.1 19.5 5.3 18.8 5.2 17.5 Z'
        className={STUDIO_TINT.amber}
      />
      <path
        d='M10.4 11.4 C10.5 10.3 11.2 9.7 12.5 9.7 L17.3 9.7 C18.6 9.8 19.3 10.5 19.4 11.7 L19.4 18.1 C19.3 19.3 18.6 20 17.3 20.1 L12.5 20.1 C11.2 20 10.5 19.3 10.4 18.1 Z'
        className={STUDIO_TINT.indigo}
      />
      <path
        d='M8.4 4.7 C8.4 3.8 8.9 3.4 9.9 3.4 L12.1 3.4 C13.1 3.4 13.6 3.8 13.6 4.7'
        strokeWidth='1.55'
      />
    </StudioSvg>
  )
}

export function FileAudio(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.pink}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
      <path d='M11.6 16.2 L11.6 11.4 L15.2 10.6 L15.2 15.2' strokeWidth='1.5' />
      <circle cx='10.3' cy='16.4' r='1.35' strokeWidth='1.5' />
      <circle cx='13.9' cy='15.4' r='1.35' strokeWidth='1.5' />
    </StudioSvg>
  )
}

export function FileCode2(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
      <path d='M10.1 12.6 L8.1 14.5 L10.1 16.4' strokeWidth='1.55' />
      <path d='M13.9 12.6 L15.9 14.5 L13.9 16.4' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function FileIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.sky}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function FileImage(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
      <circle
        cx='9.6'
        cy='11.6'
        r='1.2'
        className={STUDIO_TINT.amber}
        strokeWidth='1.4'
      />
      <path
        d='M6.3 18.5 L10.4 14.4 L12.9 16.6 L15.1 14.1 L18.2 17.6'
        strokeWidth='1.5'
      />
    </StudioSvg>
  )
}

export function FileText(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5 C5.8 4 6.8 3.6 8.6 3.6 L14 3.7 L18.6 8.1 C18.8 11.6 18.7 15 18.5 18.3 C18.4 19.6 17.5 20.3 16 20.3 L8.2 20.2 C6.6 20.2 5.7 19.5 5.6 18.1 C5.4 13.7 5.5 9.2 5.7 5 Z'
        className={STUDIO_TINT.rose}
      />
      <path d='M13.8 3.8 L13.8 8.2 L18.4 8.2' strokeWidth='1.5' />
      <path d='M8.8 12.1 C10.9 11.9 13.2 11.9 15.2 12.1' strokeWidth='1.55' />
      <path d='M8.8 15.7 C10.4 15.6 12.1 15.6 13.6 15.7' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function FileVideo(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.violet}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
      <path
        d='M10.2 11.8 L14.8 14.3 L10.2 16.8 Z'
        className={STUDIO_TINT.pink}
        strokeWidth='1.5'
      />
    </StudioSvg>
  )
}

export function FileWarning(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.7 5.2 C5.8 4.1 6.7 3.6 8.3 3.6 L13.8 3.6 L18.5 8.2 L18.5 18.4 C18.4 19.7 17.5 20.3 16 20.4 L8.2 20.4 C6.7 20.3 5.8 19.6 5.7 18.3 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M13.7 3.7 L13.7 8.3 L18.4 8.3' strokeWidth='1.55' />
      <path d='M12 10.6 C11.9 12 11.9 13.2 12 14.4' strokeWidth='1.65' />
      <circle cx='12' cy='17.2' r='0.9' fill='currentColor' stroke='none' />
    </StudioSvg>
  )
}

export function FolderOpen(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 6.8 C4.3 5.6 5.2 4.9 6.7 4.9 L9.4 4.9 L11.4 7.1 L17.3 7.1 C18.6 7.2 19.4 7.9 19.5 9.2 L19.5 11.2 L6.8 11.2 L4.4 18.2 C4.2 14.4 4.1 10.6 4.2 6.8 Z'
        className={STUDIO_TINT.amberSoft}
      />
      <path
        d='M4.6 18.8 C4.2 18.6 4 18.1 4.1 17.4 L6 11.8 C6.3 10.9 7.1 10.4 8.3 10.4 L19.1 10.4 C20 10.4 20.4 11 20.1 12 L18.3 17.6 C18 18.5 17.1 19 15.9 19.1 L5.6 19.1 C5.1 19.1 4.8 19 4.6 18.8 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M4.2 17.6 C4.1 13.9 4.1 10.3 4.2 6.8 C4.3 5.6 5.2 4.9 6.7 4.9 L9.4 4.9 L11.4 7.1 L17.2 7.1 C18.4 7.2 19.1 7.9 19.2 9.1 L19.2 10.3' />
    </StudioSvg>
  )
}

export function FolderPlus(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 6.8 C4.3 5.6 5.2 4.9 6.7 4.9 L9.4 4.9 L11.5 7.2 L17.6 7.2 C19 7.3 19.8 8.1 19.9 9.5 C20 12.2 20 14.9 19.9 17.4 C19.8 18.8 18.9 19.5 17.4 19.6 L6.6 19.6 C5.1 19.5 4.3 18.8 4.2 17.4 C4 13.9 4 10.3 4.2 6.8 Z'
        className={STUDIO_TINT.emerald}
      />
      <path d='M12 10.8 C11.9 12.6 11.9 14.4 12 16.2' strokeWidth='1.65' />
      <path d='M9.3 13.5 C11.1 13.4 12.9 13.4 14.7 13.5' strokeWidth='1.65' />
    </StudioSvg>
  )
}

export function Library(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.6 5.4 C4.7 4.6 5.4 4.2 6.4 4.2 L7.8 4.2 C8.8 4.2 9.4 4.7 9.5 5.6 L9.5 18.6 C9.4 19.5 8.8 20 7.8 20 L6.4 20 C5.4 20 4.7 19.5 4.6 18.6 Z'
        className={STUDIO_TINT.sky}
      />
      <path
        d='M10.1 5.4 C10.2 4.6 10.8 4.2 11.8 4.2 L13.2 4.2 C14.2 4.2 14.8 4.7 14.9 5.6 L14.9 18.6 C14.8 19.5 14.2 20 13.2 20 L11.8 20 C10.8 20 10.2 19.5 10.1 18.6 Z'
        className={STUDIO_TINT.violet}
      />
      <path
        d='M15.4 6.2 L18.8 5.2 L20.6 18.5 L17.2 19.6 Z'
        className={STUDIO_TINT.amber}
      />
    </StudioSvg>
  )
}

export function NotepadTextIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M5.5 6.4 C5.6 5.2 6.5 4.6 8 4.6 L16 4.6 C17.5 4.6 18.4 5.2 18.5 6.4 C18.7 10.4 18.7 14.4 18.5 18.4 C18.4 19.6 17.5 20.2 16 20.3 L8 20.3 C6.5 20.2 5.6 19.6 5.5 18.4 C5.3 14.4 5.3 10.4 5.5 6.4 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M8.5 3.3 L8.5 6' strokeWidth='1.6' />
      <path d='M12 3.3 L12 6' strokeWidth='1.6' />
      <path d='M15.5 3.3 L15.5 6' strokeWidth='1.6' />
      <path d='M8.6 10.5 C10.8 10.3 13.2 10.3 15.4 10.5' strokeWidth='1.55' />
      <path d='M8.6 14 C10.8 13.9 13.2 13.9 15.4 14' strokeWidth='1.55' />
      <path d='M8.6 17.3 C10.2 17.2 11.7 17.2 13.2 17.3' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function PaperclipIcon(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M7.2 13.2 L13.8 6.6 C15.2 5.2 17.4 5.3 18.7 6.6 C20 7.9 20.1 10.1 18.7 11.5 L11.3 18.9 C9.4 20.8 6.4 20.7 4.6 18.9 C2.8 17.1 2.7 14.1 4.6 12.2 L11.5 5.3'
        className={STUDIO_TINT.indigoSoft}
      />
      <path d='M19.2 10.8 L11.3 18.7 C9.5 20.5 6.6 20.4 4.9 18.7 C3.2 17 3.1 14.1 4.9 12.3 L12.8 4.4 C14.1 3.1 16.2 3.2 17.4 4.4 C18.6 5.6 18.7 7.7 17.4 9 L10.2 16.2 C9.5 16.9 8.3 16.9 7.6 16.2 C6.9 15.5 6.9 14.3 7.6 13.6 L14 7.2' />
    </StudioSvg>
  )
}

export function Presentation(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 5.4 C4.3 4.5 5 4.1 6.3 4.1 L17.7 4.1 C19 4.1 19.7 4.5 19.8 5.4 L19.8 14 C19.7 15.1 18.9 15.7 17.6 15.8 L6.4 15.8 C5.1 15.7 4.3 15.1 4.2 14 Z'
        className={STUDIO_TINT.indigo}
      />
      <path d='M3.2 4.1 C9 3.9 15 3.9 20.8 4.1' />
      <path d='M12 15.9 L12 19.8' />
      <path d='M8.4 19.8 L12 16.4 L15.6 19.8' />
      <path d='M8 10.8 L10.4 8.5 L12.6 10.6 L16 7.5' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function ScrollText(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M7.2 4.4 L16.8 4.4 C18.1 4.5 18.8 5.3 18.9 6.7 L18.9 16.8 C18.9 18.6 17.8 19.8 16.1 19.9 L6.4 19.9 C5 19.8 4.2 18.9 4.2 17.6 L4.2 16.2 L7.2 16.2 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M7.2 16.2 L7.2 6.5 C7.2 5.2 6.4 4.4 5.4 4.4 C4.4 4.4 3.8 5.2 3.8 6.4 L3.8 8.8 L7.1 8.8' />
      <path d='M10.1 8.8 C12.1 8.6 14 8.6 15.9 8.8' strokeWidth='1.55' />
      <path d='M10.1 12.5 C12.1 12.4 14 12.4 15.9 12.5' strokeWidth='1.55' />
      <path d='M10.1 16.1 C11.4 16 12.7 16 13.9 16.1' strokeWidth='1.55' />
    </StudioSvg>
  )
}

export function Tag(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.8 5.2 C4.9 4.2 5.9 3.9 7.6 4 C9.6 4.1 11.2 4.3 12.1 5 C14.6 7.3 17.1 9.8 19.4 12.3 C20.2 13.2 20.1 14.4 19.1 15.4 C17.6 17 16.1 18.4 14.6 19.6 C13.7 20.3 12.6 20.2 11.7 19.3 C9.2 16.9 6.9 14.4 4.9 12 C4.3 11.2 4.2 9.8 4.4 7.8 C4.5 6.8 4.6 5.8 4.8 5.2 Z'
        className={STUDIO_TINT.violet}
      />
      <circle cx='8.4' cy='8.2' r='1.35' />
    </StudioSvg>
  )
}

export function Tags(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.1 5.6 C4.2 4.7 5.1 4.4 6.6 4.5 C8.3 4.6 9.8 4.8 10.6 5.4 C12.8 7.5 15 9.7 17 12 C17.7 12.8 17.6 13.9 16.7 14.8 C15.4 16.2 14.1 17.4 12.8 18.5 C12 19.1 11 19 10.2 18.2 C8 16 6 13.8 4.2 11.6 C3.7 10.9 3.6 9.7 3.8 7.9 Z'
        className={STUDIO_TINT.violet}
      />
      <circle cx='7.3' cy='8.3' r='1.2' />
      <path d='M13.8 4.9 C16 7.1 18.1 9.3 20.1 11.6 C20.8 12.4 20.7 13.5 19.8 14.4 C18.5 15.8 17.2 17 15.9 18.1' />
    </StudioSvg>
  )
}

export function Ticket(props: StudioIconProps) {
  return (
    <StudioSvg {...props}>
      <path
        d='M4.2 7.5 C4.3 6.3 5.1 5.6 6.6 5.6 L17.4 5.6 C18.9 5.6 19.7 6.3 19.8 7.5 L19.8 9.9 C18.6 10.1 17.8 11 17.8 12 C17.8 13 18.6 13.9 19.8 14.1 L19.8 16.5 C19.7 17.7 18.9 18.4 17.4 18.4 L6.6 18.4 C5.1 18.4 4.3 17.7 4.2 16.5 L4.2 14.1 C5.4 13.9 6.2 13 6.2 12 C6.2 11 5.4 10.1 4.2 9.9 Z'
        className={STUDIO_TINT.amber}
      />
      <path d='M12.8 6.4 L12.8 8.3' strokeWidth='1.5' />
      <path d='M12.8 11 L12.8 13' strokeWidth='1.5' />
      <path d='M12.8 15.7 L12.8 17.6' strokeWidth='1.5' />
    </StudioSvg>
  )
}
