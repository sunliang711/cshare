import React, { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown } from 'lucide-react'

interface SelectOption {
  value: string
  label: string
}

interface SelectProps {
  value: string
  onChange: (value: string) => void
  options: SelectOption[]
  label: string
  disabled?: boolean
  className?: string
  size?: 'sm' | 'md'
}

export const Select: React.FC<SelectProps> = ({
  value,
  onChange,
  options,
  label,
  disabled = false,
  className = 'w-full',
  size = 'md',
}) => {
  const id = useId()
  const triggerRef = useRef<HTMLButtonElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const typeaheadRef = useRef({ text: '', time: 0 })
  const [open, setOpen] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const [position, setPosition] = useState<React.CSSProperties | null>(null)
  const selectedIndex = options.findIndex((option) => option.value === value)
  const expanded = open && !disabled && options.length > 0

  const openList = (fallbackIndex = 0) => {
    if (disabled || options.length === 0) return
    setActiveIndex(selectedIndex >= 0 ? selectedIndex : fallbackIndex)
    typeaheadRef.current = { text: '', time: 0 }
    setOpen(true)
  }

  const selectOption = (index: number) => {
    const option = options[index]
    if (!option) return
    setOpen(false)
    triggerRef.current?.focus({ preventScroll: true })
    if (option.value !== value) onChange(option.value)
  }

  useEffect(() => {
    if (disabled || options.length === 0) setOpen(false)
  }, [disabled, options.length])

  useEffect(() => {
    setActiveIndex(selectedIndex >= 0 ? selectedIndex : 0)
  }, [selectedIndex, options.length])

  useLayoutEffect(() => {
    if (!expanded) {
      setPosition(null)
      return
    }

    // 弹层挂到页面顶层，避免被弹窗、抽屉和滚动容器裁切。
    const updatePosition = () => {
      const rect = triggerRef.current?.getBoundingClientRect()
      if (!rect) return
      const margin = 8
      const gap = 6
      const below = window.innerHeight - rect.bottom - margin - gap
      const above = rect.top - margin - gap
      const desiredHeight = Math.min(280, options.length * 36 + 8)
      const openUp = below < desiredHeight && above > below
      const maxHeight = Math.max(0, Math.min(280, openUp ? above : below))
      const width = Math.min(Math.max(rect.width, 180), window.innerWidth - margin * 2)
      setPosition({
        position: 'fixed',
        left: Math.max(margin, Math.min(rect.left, window.innerWidth - width - margin)),
        width,
        maxHeight,
        ...(openUp ? { bottom: window.innerHeight - rect.top + gap } : { top: rect.bottom + gap }),
      })
    }
    const handleScroll = (event: Event) => {
      if (!listRef.current?.contains(event.target as Node)) updatePosition()
    }
    updatePosition()
    window.addEventListener('resize', updatePosition)
    window.addEventListener('scroll', handleScroll, true)
    const observer = new ResizeObserver(updatePosition)
    if (triggerRef.current) observer.observe(triggerRef.current)
    return () => {
      window.removeEventListener('resize', updatePosition)
      window.removeEventListener('scroll', handleScroll, true)
      observer.disconnect()
    }
  }, [expanded, options.length])

  useEffect(() => {
    if (!expanded) return
    const closeOutside = (event: Event) => {
      const target = event.target as Node
      if (!triggerRef.current?.contains(target) && !listRef.current?.contains(target)) {
        setOpen(false)
      }
    }
    document.addEventListener('pointerdown', closeOutside, true)
    document.addEventListener('focusin', closeOutside)
    return () => {
      document.removeEventListener('pointerdown', closeOutside, true)
      document.removeEventListener('focusin', closeOutside)
    }
  }, [expanded])

  useLayoutEffect(() => {
    if (!expanded || !position) return
    const option = listRef.current?.children[activeIndex] as HTMLElement | undefined
    option?.scrollIntoView({ block: 'nearest' })
  }, [expanded, activeIndex, position])

  const handleKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    if (event.key === 'Tab') {
      setOpen(false)
      return
    }
    if (event.key === 'Escape' && expanded) {
      event.preventDefault()
      event.stopPropagation()
      setOpen(false)
      return
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!expanded) {
        openList(event.key === 'ArrowUp' ? options.length - 1 : 0)
      } else {
        const step = event.key === 'ArrowDown' ? 1 : -1
        setActiveIndex((index) => (index + step + options.length) % options.length)
      }
      return
    }
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      if (expanded) selectOption(activeIndex)
      else openList()
      return
    }
    if (expanded && (event.key === 'Home' || event.key === 'End')) {
      event.preventDefault()
      setActiveIndex(event.key === 'Home' ? 0 : options.length - 1)
      return
    }
    // 保留原生选择框的文字定位习惯，连续输入可匹配完整前缀。
    if (event.key.length === 1 && !event.ctrlKey && !event.altKey && !event.metaKey && !event.nativeEvent.isComposing) {
      const now = Date.now()
      const previous = typeaheadRef.current
      const text = (now - previous.time < 700 ? previous.text : '') + event.key.toLowerCase()
      typeaheadRef.current = { text, time: now }
      const prefix = Array.from(text).every((char) => char === text[0]) ? text[0] : text
      const start = expanded ? activeIndex : selectedIndex
      const offset = prefix.length === 1 ? 1 : 0
      for (let step = offset; step < options.length + offset; step++) {
        const index = (Math.max(start, 0) + step) % options.length
        if (options[index].label.toLowerCase().startsWith(prefix)) {
          event.preventDefault()
          setActiveIndex(index)
          setOpen(true)
          break
        }
      }
    }
  }

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={expanded}
        aria-controls={expanded ? `${id}-listbox` : undefined}
        aria-activedescendant={expanded ? `${id}-option-${activeIndex}` : undefined}
        disabled={disabled || options.length === 0}
        onKeyDown={handleKeyDown}
        onClick={() => expanded ? setOpen(false) : openList()}
        className={`inline-flex min-w-0 items-center justify-between gap-2 border border-slate-200 dark:border-slate-700 rounded-xl bg-white dark:bg-slate-900 text-xs text-left text-slate-700 dark:text-slate-200 hover:border-indigo-300 dark:hover:border-indigo-500/60 focus:outline-none focus:border-indigo-400 focus:ring-2 focus:ring-indigo-500/15 disabled:opacity-50 disabled:bg-slate-50 dark:disabled:bg-slate-800 ${size === 'sm' ? 'px-3 py-1.5' : 'px-3 py-2'} ${className}`}
      >
        <span className="truncate">{options[selectedIndex]?.label || value}</span>
        <ChevronDown aria-hidden="true" className={`w-3.5 h-3.5 shrink-0 text-slate-400 transition-transform ${expanded ? 'rotate-180' : ''}`} />
      </button>
      {expanded && position && createPortal(
        <div
          ref={listRef}
          id={`${id}-listbox`}
          role="listbox"
          aria-label={label}
          style={position}
          className="z-[100] overflow-y-auto overscroll-contain rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 p-1 shadow-xl shadow-slate-900/10 dark:shadow-black/30"
          onPointerDown={(event) => event.preventDefault()}
          onClick={(event) => event.stopPropagation()}
        >
          {options.map((option, index) => (
            <div
              key={option.value}
              id={`${id}-option-${index}`}
              role="option"
              aria-selected={option.value === value}
              onPointerMove={() => setActiveIndex(index)}
              onClick={() => selectOption(index)}
              className={`flex min-h-9 cursor-pointer items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-xs break-words ${
                index === activeIndex
                  ? 'bg-indigo-50 dark:bg-indigo-500/20 text-indigo-700 dark:text-indigo-200'
                  : option.value === value
                  ? 'bg-slate-50 dark:bg-slate-800/60 text-indigo-600 dark:text-indigo-300'
                  : 'text-slate-600 dark:text-slate-300'
              }`}
            >
              <span className={option.value === value ? 'min-w-0 font-medium' : 'min-w-0'}>{option.label}</span>
              <span className="w-3.5 shrink-0">
                {option.value === value && <Check aria-hidden="true" className="w-3.5 h-3.5 text-indigo-600 dark:text-indigo-400" />}
              </span>
            </div>
          ))}
        </div>,
        document.body,
      )}
    </>
  )
}
