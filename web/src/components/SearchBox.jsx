import React, { useState, useRef, useEffect } from 'react'
import { getSearchSuggest } from '../api'

// SearchBox:搜索框带下拉建议。输入关键词后显示「名称 / 进化链」分类建议,
// 点击建议即按该物种列表筛选;直接回退则按原关键词模糊搜索(含进化链扩展)。
// 参考图:🔍 图标 + 下拉列表,每行 "文本 · 类别"。
export default function SearchBox({ value, onChange, onSearch }) {
  const [query, setQuery] = useState(value || '')
  const [suggestions, setSuggestions] = useState([])
  const [open, setOpen] = useState(false)
  const [activeIdx, setActiveIdx] = useState(-1)
  const timerRef = useRef(null)
  const boxRef = useRef(null)

  useEffect(() => { setQuery(value || '') }, [value])

  // 点击外部关闭下拉
  useEffect(() => {
    const onDocClick = (e) => {
      if (boxRef.current && !boxRef.current.contains(e.target)) setOpen(false)
    }
    document.addEventListener('mousedown', onDocClick)
    return () => document.removeEventListener('mousedown', onDocClick)
  }, [])

  const fetchSuggestions = (q) => {
    if (timerRef.current) clearTimeout(timerRef.current)
    if (!q.trim()) { setSuggestions([]); setOpen(false); return }
    timerRef.current = setTimeout(() => {
      getSearchSuggest(q).then((items) => {
        setSuggestions(items || [])
        setOpen(true)
        setActiveIdx(-1)
      }).catch(() => {})
    }, 200)
  }

  const handleChange = (e) => {
    const v = e.target.value
    setQuery(v)
    onChange(v)
    fetchSuggestions(v)
  }

  const pickSuggestion = (item) => {
    if (item.species.length === 1) {
      // 名称匹配:直接用物种名搜索
      setQuery(item.species[0])
      onChange(item.species[0])
      onSearch(item.species[0])
    } else {
      // 进化链分支:用物种列表精确筛选,search 留空,传 form 按形态过滤;
      // label 单独回传,避免父级把 search 置空后输入框里的链名被清掉。
      setQuery(item.label)
      onChange('')
      onSearch('', item.species, item.form, item.label)
    }
    setSuggestions([])
    setOpen(false)
  }

  const handleKeyDown = (e) => {
    if (!open || suggestions.length === 0) {
      if (e.key === 'Enter') { onSearch(query); setOpen(false) }
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActiveIdx((i) => (i + 1) % suggestions.length)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActiveIdx((i) => (i - 1 + suggestions.length) % suggestions.length)
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (activeIdx >= 0 && activeIdx < suggestions.length) {
        pickSuggestion(suggestions[activeIdx])
      } else {
        onSearch(query)
        setOpen(false)
      }
    } else if (e.key === 'Escape') {
      setOpen(false)
    }
  }

  const catLabel = (type) => type === 'chain' ? '进化链' : type === 'pet' ? '宠物' : '名称'

  return (
    <div className="search-box" ref={boxRef}>
      <span className="search-icon">🔍</span>
      <input
        className="input search-input"
        placeholder="搜索昵称 / 种类 / 进化链"
        value={query}
        onChange={handleChange}
        onKeyDown={handleKeyDown}
        onFocus={() => { if (suggestions.length) setOpen(true) }}
      />
      {open && suggestions.length > 0 && (
        <div className="search-dropdown">
          {suggestions.map((item, i) => (
            <div
              key={i}
              className={'search-suggestion' + (i === activeIdx ? ' active' : '')}
              onMouseEnter={() => setActiveIdx(i)}
              onClick={() => pickSuggestion(item)}
            >
              <span className="search-suggestion-label">{item.label}</span>
              <span className="search-suggestion-cat"> · {catLabel(item.type)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
