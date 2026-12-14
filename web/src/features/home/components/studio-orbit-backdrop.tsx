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
import { useEffect, useRef, useState, type CSSProperties } from 'react'

import { useMediaQuery } from '@/hooks/use-media-query'
import { getLobeIcon } from '@/lib/lobe-icon'

import {
  STUDIO_PROVIDERS,
  type StudioBackdropEffect,
  type StudioProviderId,
} from '../lib/studio-workbench'

// Alternate contrasting palettes independently of the nodes' orbital positions.
const CYCLE_ORDER: readonly StudioProviderId[] = [
  'kimi',
  'minimax',
  'gemini',
  'claude',
  'deepseek',
  'openai',
  'zhipu',
  'qwen',
]

interface StudioOrbitBackdropProps {
  effect: StudioBackdropEffect
  activeProviderId: StudioProviderId
  autoCycle: boolean
  pulseKey: number
}

export function StudioOrbitBackdrop(props: StudioOrbitBackdropProps) {
  const reduced = useMediaQuery('(prefers-reduced-motion: reduce)')
  const [cycleIndex, setCycleIndex] = useState(() =>
    Math.max(0, CYCLE_ORDER.indexOf(props.activeProviderId))
  )
  const cycling = props.autoCycle && props.effect !== 'none' && !reduced
  useEffect(() => {
    if (!cycling) return
    const timer = window.setInterval(() => {
      if (document.hidden) return
      setCycleIndex((index) => (index + 1) % CYCLE_ORDER.length)
    }, 4200)
    return () => window.clearInterval(timer)
  }, [cycling])

  const providerId = props.autoCycle
    ? CYCLE_ORDER[cycleIndex]
    : props.activeProviderId
  const activeIdx = Math.max(
    0,
    STUDIO_PROVIDERS.findIndex((item) => item.id === providerId)
  )
  const activeSpec = STUDIO_PROVIDERS[activeIdx]

  const containerRef = useRef<HTMLDivElement>(null)
  const svgRef = useRef<SVGSVGElement>(null)
  const nodeRefs = useRef<(HTMLDivElement | null)[]>([])

  const weights = useRef<number[]>([])
  const pulseRef = useRef(0)

  useEffect(() => {
    pulseRef.current = !reduced && props.pulseKey > 0 ? 0.01 : 0
  }, [props.pulseKey, reduced])

  useEffect(() => {
    if (props.effect === 'none') return

    let rafId = 0
    let lastNow = performance.now()

    const draw = (now: number) => {
      const container = containerRef.current
      const svg = svgRef.current
      if (!container || !svg) return

      const dt = Math.min(0.05, Math.max(0, (now - lastNow) / 1000))
      lastNow = now
      const t = reduced ? 1.8 : now / 1000

      const w = container.clientWidth || window.innerWidth || 1280
      const h = container.clientHeight || window.innerHeight || 800
      svg.setAttribute('viewBox', `0 0 ${w} ${h}`)

      const isLight = !document.documentElement.classList.contains('dark')
      const baseStroke = isLight ? '#0f172a' : '#fff'
      const cx = w * 0.5
      const cy = h * (w < 760 ? 0.44 : 0.48)

      const step = reduced ? 1 : Math.min(1, dt * 5)
      for (let i = 0; i < STUDIO_PROVIDERS.length; i++) {
        const target = i === activeIdx ? 1 : 0
        const previous = weights.current[i] ?? target
        weights.current[i] = previous + (target - previous) * step
      }

      if (pulseRef.current > 0) {
        pulseRef.current += dt * 0.9
        if (pulseRef.current >= 1) pulseRef.current = 0
      }

      if (props.effect === 'orbit') {
        const rx1 = Math.min(w * 0.45, 560)
        const ry1 = Math.min(h * 0.34, 248)
        const rx2 = rx1 * 0.78
        const ry2 = ry1 * 0.78

        let out = `<ellipse cx="${cx}" cy="${cy}" rx="${rx1.toFixed(1)}" ry="${ry1.toFixed(1)}" fill="none" stroke="currentColor" stroke-opacity="0.16" stroke-width="1" transform="rotate(-9 ${cx} ${cy})"/>`
        out += `<ellipse cx="${cx}" cy="${cy}" rx="${rx2.toFixed(1)}" ry="${ry2.toFixed(1)}" fill="none" stroke="${baseStroke}" stroke-opacity="0.085" stroke-width="1" stroke-dasharray="4 7" transform="rotate(8 ${cx} ${cy})"/>`
        if (pulseRef.current > 0) {
          const p = pulseRef.current
          out += `<ellipse cx="${cx}" cy="${cy}" rx="${(rx1 * (0.55 + p * 0.55)).toFixed(1)}" ry="${(ry1 * (0.55 + p * 0.55)).toFixed(1)}" fill="none" stroke="currentColor" stroke-opacity="${((1 - p) * 0.34).toFixed(3)}" stroke-width="1.4" transform="rotate(-9 ${cx} ${cy})"/>`
        }
        svg.innerHTML = out

        const tilt1 = (-9 * Math.PI) / 180
        const tilt2 = (8 * Math.PI) / 180
        for (let i = 0; i < STUDIO_PROVIDERS.length; i++) {
          const el = nodeRefs.current[i]
          if (!el) continue
          const outer = i % 2 === 0
          const speed = outer ? 0.12 : -0.16
          const ang = (i / STUDIO_PROVIDERS.length) * Math.PI * 2 + t * speed
          const rx = outer ? rx1 : rx2
          const ry = outer ? ry1 : ry2
          const tilt = outer ? tilt1 : tilt2

          const lx = Math.cos(ang) * rx
          const ly = Math.sin(ang) * ry
          const x = cx + lx * Math.cos(tilt) - ly * Math.sin(tilt)
          const y = cy + lx * Math.sin(tilt) + ly * Math.cos(tilt)
          const depth = (Math.sin(ang) + 1) / 2
          const weight = weights.current[i]
          const baseScale = w < 680 ? 0.72 : 0.78 + depth * 0.2
          const baseOpacity = w < 680 ? 0.12 : 0.3 + depth * 0.32
          const scale =
            baseScale + ((w < 680 ? 0.94 : 1.06) - baseScale) * weight
          const opacity =
            baseOpacity + ((w < 680 ? 0.52 : 0.96) - baseOpacity) * weight

          el.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0) translate(-50%, -50%) scale(${scale.toFixed(3)})`
          el.style.opacity = opacity.toFixed(3)
          el.style.zIndex = i === activeIdx ? '2' : '1'
        }
      } else if (props.effect === 'resonance') {
        const minDim = Math.min(w, h)
        const rings = [
          {
            r: minDim * 0.25,
            dash: '44 26 90 30',
            rot: t * 5,
            op: 0.14,
            sw: 1.2,
            brand: true,
          },
          {
            r: minDim * 0.34,
            dash: '120 38 30 42',
            rot: -t * 3.8,
            op: 0.11,
            sw: 1.1,
            brand: false,
          },
          {
            r: minDim * 0.43,
            dash: '66 44 160 50',
            rot: t * 2.6,
            op: 0.095,
            sw: 1,
            brand: true,
          },
          {
            r: minDim * 0.53,
            dash: '180 60 40 50',
            rot: -t * 1.9,
            op: 0.075,
            sw: 1,
            brand: false,
          },
        ]
        let out = ''
        const tickR = minDim * 0.47
        for (let i = 0; i < STUDIO_PROVIDERS.length; i++) {
          const mod = STUDIO_PROVIDERS[i]
          const ang =
            (i / STUDIO_PROVIDERS.length) * Math.PI * 2 - Math.PI / 2 + t * 0.03
          const weight = weights.current[i]
          const active = i === activeIdx
          const x1 = cx + Math.cos(ang) * (tickR - 6)
          const y1 = cy + Math.sin(ang) * (tickR - 6)
          const x2 = cx + Math.cos(ang) * (tickR + 6 + weight * 10)
          const y2 = cy + Math.sin(ang) * (tickR + 6 + weight * 10)
          out += `<line x1="${x1.toFixed(1)}" y1="${y1.toFixed(1)}" x2="${x2.toFixed(1)}" y2="${y2.toFixed(1)}" stroke="${active ? 'currentColor' : baseStroke}" stroke-opacity="${0.14 + weight * 0.58}" stroke-width="${1 + weight}" stroke-linecap="round"/>`
          if (w > 680) {
            const tx = cx + Math.cos(ang) * (tickR + 30)
            const ty = cy + Math.sin(ang) * (tickR + 30)
            const labelColor = isLight ? '#64748b' : '#6b7280'
            out += `<text x="${tx.toFixed(1)}" y="${ty.toFixed(1)}" text-anchor="middle" dominant-baseline="middle" fill="${active ? 'currentColor' : labelColor}" fill-opacity="${0.42 + weight * 0.46}" font-size="11" font-family="ui-monospace,monospace">${mod.label}</text>`
          }
        }
        for (const ring of rings) {
          out += `<circle cx="${cx}" cy="${cy}" r="${ring.r.toFixed(1)}" fill="none" stroke="${ring.brand ? 'currentColor' : baseStroke}" stroke-opacity="${ring.op}" stroke-width="${ring.sw}" stroke-dasharray="${ring.dash}" stroke-linecap="round" transform="rotate(${ring.rot.toFixed(2)} ${cx} ${cy})"/>`
        }
        if (pulseRef.current > 0) {
          const p = pulseRef.current
          out += `<circle cx="${cx}" cy="${cy}" r="${(minDim * (0.14 + p * 0.52)).toFixed(1)}" fill="none" stroke="currentColor" stroke-opacity="${((1 - p) * 0.36).toFixed(3)}" stroke-width="1.6"/>`
        }
        svg.innerHTML = out
      } else if (props.effect === 'stream') {
        let out = `<defs><linearGradient id="studio-fiber-grad" x1="0" y1="0" x2="1" y2="0"><stop offset="0%" stop-color="currentColor" stop-opacity="0"/><stop offset="30%" stop-color="currentColor" stop-opacity="0.45"/><stop offset="50%" stop-color="var(--studio-backdrop-accent)" stop-opacity="0.65"/><stop offset="70%" stop-color="currentColor" stop-opacity="0.45"/><stop offset="100%" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs>`
        const fiberCount = 7
        for (let i = 0; i < fiberCount; i++) {
          const norm = i / (fiberCount - 1) - 0.5
          const spread = h * 0.54
          const yStart = cy + norm * spread + Math.sin(t * 0.45 + i) * 22
          const yEnd = cy - norm * spread * 0.85 + Math.cos(t * 0.4 + i) * 22
          const c1y =
            cy + norm * spread * 0.25 + Math.sin(t * 0.6 + i * 1.1) * 28
          const c2y =
            cy - norm * spread * 0.25 + Math.cos(t * 0.55 + i * 1.3) * 28
          out += `<path d="M 0,${yStart.toFixed(1)} C ${(w * 0.34).toFixed(1)},${c1y.toFixed(1)} ${(w * 0.66).toFixed(1)},${c2y.toFixed(1)} ${w},${yEnd.toFixed(1)}" fill="none" stroke="url(#studio-fiber-grad)" stroke-width="${i === 3 ? 1.35 : 1}" stroke-opacity="0.28"/>`
          for (let k = 0; k < 2; k++) {
            const u = (t * (0.11 + (i % 3) * 0.03) + i * 0.19 + k * 0.5) % 1
            const inv = 1 - u
            const px =
              3 * inv * inv * u * (w * 0.34) +
              3 * inv * u * u * (w * 0.66) +
              u * u * u * w
            const py =
              inv * inv * inv * yStart +
              3 * inv * inv * u * c1y +
              3 * inv * u * u * c2y +
              u * u * u * yEnd
            const fade = Math.sin(u * Math.PI)
            const r = 2.1 + (k === 0 ? 1.1 : 0)
            out += `<circle cx="${px.toFixed(1)}" cy="${py.toFixed(1)}" r="${r.toFixed(1)}" fill="${k === 0 ? 'currentColor' : 'var(--studio-backdrop-accent)'}" fill-opacity="${(fade * 0.78).toFixed(3)}"/>`
            out += `<circle cx="${px.toFixed(1)}" cy="${py.toFixed(1)}" r="${(r * 3.2).toFixed(1)}" fill="currentColor" fill-opacity="${(fade * 0.13).toFixed(3)}"/>`
          }
        }
        svg.innerHTML = out
      }

      if (!reduced) {
        rafId = window.requestAnimationFrame(draw)
      }
    }

    rafId = window.requestAnimationFrame(draw)
    return () => window.cancelAnimationFrame(rafId)
  }, [props.effect, reduced, activeIdx])

  if (props.effect === 'none') return null

  const style = {
    '--studio-brand-rgb': activeSpec.rgb,
    '--studio-backdrop-accent': activeSpec.hex2,
  } as CSSProperties

  return (
    <div
      ref={containerRef}
      aria-hidden='true'
      className='studio-backdrop'
      data-active-provider={activeSpec.id}
      style={style}
    >
      <div className='studio-backdrop-wash' />
      <svg
        ref={svgRef}
        className='studio-backdrop-svg'
        preserveAspectRatio='none'
      />
      {props.effect === 'orbit' && (
        <div className='studio-orbit-nodes'>
          {STUDIO_PROVIDERS.map((item, idx) => {
            const isActive = idx === activeIdx
            return (
              <div
                key={item.id}
                ref={(el) => {
                  nodeRefs.current[idx] = el
                }}
                className={
                  isActive ? 'studio-orbit-node is-active' : 'studio-orbit-node'
                }
              >
                <span className='inline-flex size-4 shrink-0 items-center justify-center'>
                  {getLobeIcon(item.iconKey, 16)}
                </span>
                <span>{item.label}</span>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
