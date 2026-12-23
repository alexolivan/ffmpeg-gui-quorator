import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

export interface ThemedSelectOption {
  value: string;
  label: string;
}

interface ThemedSelectProps {
  value: string;
  options: ThemedSelectOption[];
  onChange: (value: string) => void;
  ariaLabel?: string;
  className?: string;
  buttonClassName?: string;
  mono?: boolean;
  disabled?: boolean;
}

interface MenuPosition {
  top: number;
  left: number;
  width: number;
  maxHeight: number;
}

const MAX_MENU_HEIGHT = 224;
const VIEWPORT_MARGIN = 8;
const MENU_GAP = 4;
const MIN_MENU_WIDTH = 84;

export function ThemedSelect({
  value,
  options,
  onChange,
  ariaLabel,
  className = '',
  buttonClassName = '',
  mono = false,
  disabled = false,
}: ThemedSelectProps) {
  const [open, setOpen] = useState(false);
  const [highlightedIndex, setHighlightedIndex] = useState(-1);
  const [menuPos, setMenuPos] = useState<MenuPosition | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLUListElement | null>(null);

  const selectedIndex = options.findIndex((opt) => opt.value === value);
  const selectedOption = selectedIndex >= 0 ? options[selectedIndex] : undefined;

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    const rect = trigger.getBoundingClientRect();
    const estimatedHeight = Math.min(MAX_MENU_HEIGHT, Math.max(40, options.length * 32 + 8));
    const spaceBelow = window.innerHeight - rect.bottom - VIEWPORT_MARGIN - MENU_GAP;
    const spaceAbove = rect.top - VIEWPORT_MARGIN - MENU_GAP;
    const openUpward = spaceBelow < estimatedHeight && spaceAbove > spaceBelow;
    const availableHeight = openUpward ? spaceAbove : spaceBelow;
    const maxHeight = Math.max(80, Math.min(MAX_MENU_HEIGHT, availableHeight));
    const width = Math.max(rect.width, MIN_MENU_WIDTH);
    const maxLeft = Math.max(VIEWPORT_MARGIN, window.innerWidth - width - VIEWPORT_MARGIN);
    const left = Math.min(Math.max(VIEWPORT_MARGIN, rect.left), maxLeft);
    const menuHeight = Math.min(estimatedHeight, maxHeight);
    const top = openUpward
      ? Math.max(VIEWPORT_MARGIN, rect.top - menuHeight - MENU_GAP)
      : rect.bottom + MENU_GAP;

    setMenuPos({ top, left, width, maxHeight });
  }, [options.length]);

  useLayoutEffect(() => {
    if (!open) return;
    updatePosition();
  }, [open, updatePosition]);

  useEffect(() => {
    if (!open) return;

    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      setOpen(false);
    };

    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false);
        triggerRef.current?.focus();
      }
    };

    const handleResize = () => setOpen(false);
    const handleScroll = (event: Event) => {
      const target = event.target as Node | null;
      if (target && menuRef.current?.contains(target)) {
        return;
      }
      setOpen(false);
    };

    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleEscape);
    window.addEventListener('resize', handleResize);
    window.addEventListener('scroll', handleScroll, true);

    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleEscape);
      window.removeEventListener('resize', handleResize);
      window.removeEventListener('scroll', handleScroll, true);
    };
  }, [open]);

  const openMenu = () => {
    if (disabled || options.length === 0) return;
    setHighlightedIndex(selectedIndex >= 0 ? selectedIndex : 0);
    setOpen(true);
  };

  const commitSelection = (nextValue: string) => {
    setOpen(false);
    triggerRef.current?.focus();
    if (nextValue !== value) {
      onChange(nextValue);
    }
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    if (disabled || options.length === 0) return;

    switch (event.key) {
      case 'ArrowDown': {
        event.preventDefault();
        if (!open) {
          openMenu();
          return;
        }
        setHighlightedIndex((prev) => (prev + 1) % options.length);
        return;
      }
      case 'ArrowUp': {
        event.preventDefault();
        if (!open) {
          openMenu();
          return;
        }
        setHighlightedIndex((prev) => (prev <= 0 ? options.length - 1 : prev - 1));
        return;
      }
      case 'Enter':
      case ' ': {
        event.preventDefault();
        if (!open) {
          openMenu();
          return;
        }
        const target = options[highlightedIndex >= 0 ? highlightedIndex : selectedIndex];
        if (target) {
          commitSelection(target.value);
        }
        return;
      }
      case 'Escape': {
        if (open) {
          event.preventDefault();
          setOpen(false);
        }
        return;
      }
      default:
        return;
    }
  };

  return (
    <div className={`relative ${className}`}>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="listbox"
        disabled={disabled}
        onClick={() => (open ? setOpen(false) : openMenu())}
        onKeyDown={handleKeyDown}
        className={`w-full flex items-center justify-between gap-2 rounded-lg border border-[var(--glass-border)] hover:border-[var(--glass-border-hover)] bg-[var(--select-bg)] text-[var(--text-primary)] transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed text-left ${
          mono ? 'font-mono' : ''
        } ${buttonClassName || 'px-2.5 py-1.5 text-xs'}`}
      >
        <span className="truncate">{selectedOption ? selectedOption.label : value}</span>
        <svg
          aria-hidden="true"
          viewBox="0 0 20 20"
          fill="none"
          stroke="currentColor"
          strokeWidth={2}
          strokeLinecap="round"
          strokeLinejoin="round"
          className={`w-3.5 h-3.5 shrink-0 text-[var(--text-secondary)] transition-transform duration-150 ${
            open ? 'rotate-180' : ''
          }`}
        >
          <path d="M6 8l4 4 4-4" />
        </svg>
      </button>

      {open &&
        menuPos &&
        createPortal(
          <ul
            ref={menuRef}
            role="listbox"
            aria-label={ariaLabel}
            style={{
              position: 'fixed',
              top: menuPos.top,
              left: menuPos.left,
              width: menuPos.width,
              maxHeight: menuPos.maxHeight,
            }}
            className={`z-[100] overflow-y-auto rounded-lg border border-[var(--glass-border-hover)] bg-[var(--select-bg)] text-[var(--text-primary)] shadow-[var(--card-shadow)] py-1 ${
              mono ? 'font-mono' : ''
            }`}
          >
            {options.map((opt, idx) => {
              const isSelected = opt.value === value;
              const isHighlighted = idx === highlightedIndex;
              return (
                <li
                  key={opt.value}
                  role="option"
                  aria-selected={isSelected}
                  onMouseEnter={() => setHighlightedIndex(idx)}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    commitSelection(opt.value);
                  }}
                  className={`px-2.5 py-1.5 text-xs cursor-pointer truncate transition-colors ${
                    isSelected
                      ? 'text-brand-lime bg-brand-lime/15 font-semibold'
                      : isHighlighted
                        ? 'bg-[var(--glass-border)] text-[var(--text-primary)]'
                        : 'text-[var(--text-primary)] hover:bg-[var(--glass-border)]'
                  }`}
                >
                  {opt.label}
                </li>
              );
            })}
          </ul>,
          document.body
        )}
    </div>
  );
}
