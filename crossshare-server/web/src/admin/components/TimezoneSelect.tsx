import React, { useEffect, useMemo, useRef, useState } from 'react'
import { Check, ChevronDown, MapPin, Search } from 'lucide-react'
import { useI18n } from '../contexts/I18nContext'

interface TimezoneOption {
  id: string
  offset: string
  searchText: string
}

const FALLBACK_TIMEZONES = [
  'UTC',
  'Asia/Shanghai',
  'Asia/Singapore',
  'Asia/Tokyo',
  'Asia/Hong_Kong',
  'Asia/Seoul',
  'Europe/London',
  'Europe/Berlin',
  'America/New_York',
  'America/Los_Angeles',
  'Australia/Sydney',
]

function getAllTimezoneIds(): string[] {
  try {
    const intlAny = Intl as unknown as { supportedValuesOf?: (key: string) => string[] }
    if (typeof intlAny.supportedValuesOf === 'function') {
      const list = intlAny.supportedValuesOf('timeZone')
      if (Array.isArray(list) && list.length > 0) {
        return Array.from(new Set(['UTC', ...list]))
      }
    }
  } catch {
    // Fallback below
  }
  return FALLBACK_TIMEZONES
}

function getTimezoneOffsetLabel(tz: string, refDate: Date): string {
  try {
    const parts = new Intl.DateTimeFormat('en-US', {
      timeZone: tz,
      timeZoneName: 'shortOffset',
    }).formatToParts(refDate)
    return parts.find((p) => p.type === 'timeZoneName')?.value || ''
  } catch {
    return ''
  }
}

function getBrowserTimezone(): string {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (tz && tz.toLowerCase() !== 'local') {
      return tz
    }
  } catch {
    // ignore
  }
  return ''
}

interface TimezoneSelectProps {
  value: string
  onChange: (tz: string) => void
  placeholder?: string
  disabled?: boolean
}

export const TimezoneSelect: React.FC<TimezoneSelectProps> = ({
  value,
  onChange,
  placeholder,
  disabled = false,
}) => {
  const { t } = useI18n()
  const containerRef = useRef<HTMLDivElement>(null)
  const searchInputRef = useRef<HTMLInputElement>(null)

  const [open, setOpen] = useState(false)
  const [openUp, setOpenUp] = useState(false)
  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)

  const options = useMemo<TimezoneOption[]>(() => {
    const now = new Date()
    const ids = getAllTimezoneIds()
    if (value && !ids.includes(value)) {
      ids.unshift(value)
    }
    return ids.map((id) => {
      const offset = getTimezoneOffsetLabel(id, now)
      return {
        id,
        offset,
        searchText: `${id} ${offset}`.toLowerCase(),
      }
    })
  }, [value])

  const browserTz = useMemo(() => getBrowserTimezone(), [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter((opt) => opt.searchText.includes(q))
  }, [options, query])

  const trimmedQuery = query.trim()
  const showCustomOption =
    trimmedQuery !== '' &&
    !/\s/.test(trimmedQuery) &&
    trimmedQuery.toLowerCase() !== 'local' &&
    !options.some((opt) => opt.id.toLowerCase() === trimmedQuery.toLowerCase())

  useEffect(() => {
    setActiveIndex(0)
  }, [query, open])

  useEffect(() => {
    if (!open) return
    const handleClickOutside = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handleClickOutside)
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [open])

  useEffect(() => {
    if (open) {
      requestAnimationFrame(() => searchInputRef.current?.focus())
    } else {
      setQuery('')
    }
  }, [open])

  const selectedOption = options.find((opt) => opt.id === value)

  const toggleOpen = () => {
    if (disabled) return
    if (!open && containerRef.current) {
      const rect = containerRef.current.getBoundingClientRect()
      const spaceBelow = window.innerHeight - rect.bottom
      setOpenUp(spaceBelow < 320 && rect.top > spaceBelow)
    }
    setOpen((prev) => !prev)
  }

  const handleSelect = (tz: string) => {
    onChange(tz)
    setOpen(false)
  }

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      setOpen(false)
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActiveIndex((idx) => Math.min(idx + 1, Math.max(0, filtered.length - 1)))
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActiveIndex((idx) => Math.max(idx - 1, 0))
      return
    }
    if (e.key === 'Enter') {
      e.preventDefault()
      if (filtered.length > 0 && filtered[activeIndex]) {
        handleSelect(filtered[activeIndex].id)
      } else if (showCustomOption) {
        handleSelect(trimmedQuery)
      }
    }
  }

  return (
    <div ref={containerRef} className="relative w-full max-w-sm">
      <button
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={toggleOpen}
        className="w-full flex items-center justify-between gap-2 px-3 py-2 border border-slate-200 dark:border-slate-700 rounded-xl text-xs bg-white dark:bg-slate-900 text-left hover:border-indigo-300 dark:hover:border-indigo-500/60 focus:outline-none focus:border-indigo-400 focus:ring-2 focus:ring-indigo-500/10"
      >
        <div className="flex items-center gap-2 min-w-0">
          <span className="font-mono text-slate-900 dark:text-slate-100 truncate">
            {value || placeholder || 'UTC'}
          </span>
          {selectedOption?.offset && (
            <span className="shrink-0 px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-[10px] font-mono text-slate-500 dark:text-slate-400">
              {selectedOption.offset}
            </span>
          )}
        </div>
        <ChevronDown className={`w-3.5 h-3.5 shrink-0 text-slate-400 transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && (
        <div
          className={`absolute left-0 right-0 z-30 rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 shadow-xl overflow-hidden ${
            openUp ? 'bottom-full mb-1.5' : 'top-full mt-1.5'
          }`}
          onKeyDown={handleKeyDown}
        >
          <div className="p-2 border-b border-slate-100 dark:border-slate-800 space-y-1.5">
            <div className="relative">
              <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                ref={searchInputRef}
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('settings.cronTimezoneSearchPlaceholder')}
                className="w-full pl-8 pr-2.5 py-1.5 border rounded-lg text-xs"
              />
            </div>
            {browserTz && browserTz !== value && (
              <button
                type="button"
                onClick={() => handleSelect(browserTz)}
                className="w-full flex items-center gap-1.5 px-2 py-1 rounded-lg text-[11px] text-indigo-600 dark:text-indigo-400 hover:bg-indigo-50 dark:hover:bg-indigo-500/10 text-left"
              >
                <MapPin className="w-3 h-3 shrink-0" />
                <span className="truncate">{t('settings.cronTimezoneUseLocal', { tz: browserTz })}</span>
              </button>
            )}
          </div>

          <div role="listbox" className="max-h-60 overflow-y-auto py-1">
            {filtered.map((opt, idx) => {
              const selected = opt.id === value
              const active = idx === activeIndex
              return (
                <button
                  key={opt.id}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => handleSelect(opt.id)}
                  className={`w-full flex items-center justify-between gap-2 px-3 py-1.5 text-xs text-left ${
                    selected
                      ? 'bg-indigo-50 dark:bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 font-medium'
                      : active
                      ? 'bg-slate-100 dark:bg-slate-800 text-slate-900 dark:text-slate-100'
                      : 'text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800/60'
                  }`}
                >
                  <span className="font-mono truncate">{opt.id}</span>
                  <span className="flex items-center gap-1.5 shrink-0">
                    {opt.offset && (
                      <span className="text-[11px] font-mono text-slate-400">{opt.offset}</span>
                    )}
                    {selected && <Check className="w-3.5 h-3.5 text-indigo-600 dark:text-indigo-400" />}
                  </span>
                </button>
              )
            })}

            {filtered.length === 0 && !showCustomOption && (
              <div className="px-3 py-4 text-center text-xs text-slate-400">
                {t('settings.cronTimezoneEmpty')}
              </div>
            )}

            {showCustomOption && (
              <button
                type="button"
                onClick={() => handleSelect(trimmedQuery)}
                className="w-full px-3 py-2 text-xs text-left text-indigo-600 dark:text-indigo-400 hover:bg-indigo-50 dark:hover:bg-indigo-500/10 font-mono border-t border-slate-100 dark:border-slate-800"
              >
                {t('settings.cronTimezoneUseCustom', { tz: trimmedQuery })}
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
