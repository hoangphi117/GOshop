"use client";

import React, {
  useState,
  useRef,
  useEffect,
  useLayoutEffect,
  useCallback,
} from "react";
import { createPortal } from "react-dom";
import {
  Cpu,
  HardDrive,
  Monitor,
  Battery,
  Camera,
  Layers,
  Volume2,
  Wifi,
  Zap,
} from "lucide-react";

interface SpecItem {
  key: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  value: string;
  fullValue: string;
}

function formatSpecLabel(key: string): string {
  return key.replace(/[_-]+/g, " ").replace(/\s+/g, " ").trim();
}

/**
 * Mapping of spec keys to suitable icon and clean value extraction.
 */
function getSpecItem(key: string, val: unknown): SpecItem | null {
  if (val === undefined || val === null) return null;
  const raw = String(val).trim();
  if (!raw) return null;

  const lowerKey = key.toLowerCase();
  const label = formatSpecLabel(key);

  // 1. CPU / Processor
  if (
    lowerKey.includes("cpu") ||
    lowerKey.includes("processor") ||
    lowerKey.includes("chip")
  ) {
    return { key, label, icon: Cpu, value: raw, fullValue: raw };
  }

  // 2. RAM / Memory
  if (lowerKey === "ram" || lowerKey.includes("memory")) {
    return {
      key,
      label,
      icon: Zap,
      value: raw.replace(/\s*lpddr\w*/i, ""),
      fullValue: raw,
    };
  }

  // 3. Storage / SSD / ROM / Hard Drive
  if (
    lowerKey.includes("storage") ||
    lowerKey.includes("ssd") ||
    lowerKey.includes("rom")
  ) {
    return {
      key,
      label,
      icon: HardDrive,
      value: raw.replace(/\s*ufs\s*[\d.]+/i, "").replace(/\s*nvme/i, ""),
      fullValue: raw,
    };
  }

  // 4. Display / Screen
  if (lowerKey.includes("display") || lowerKey.includes("screen")) {
    return {
      key,
      label,
      icon: Monitor,
      value: raw
        .replace(/\s*oled/i, "")
        .replace(/\s*amoled/i, "")
        .replace(/\s*120hz/i, ""),
      fullValue: raw,
    };
  }

  // 5. Battery / Power
  if (lowerKey.includes("battery")) {
    return { key, label, icon: Battery, value: raw, fullValue: raw };
  }

  // 6. Camera / Sensor / Resolution
  if (
    lowerKey.includes("sensor") ||
    lowerKey.includes("camera") ||
    lowerKey.includes("resolution")
  ) {
    return { key, label, icon: Camera, value: raw, fullValue: raw };
  }

  // 7. Audio / Sound / ANC
  if (
    lowerKey.includes("anc") ||
    lowerKey.includes("audio") ||
    lowerKey.includes("driver")
  ) {
    return {
      key,
      label,
      icon: Volume2,
      value: raw.replace("Adaptive Active Noise Cancellation", "ANC"),
      fullValue: raw,
    };
  }

  // 8. Connectivity / Wireless / Bluetooth
  if (
    lowerKey.includes("connect") ||
    lowerKey.includes("bluetooth") ||
    lowerKey.includes("wireless")
  ) {
    return { key, label, icon: Wifi, value: raw, fullValue: raw };
  }

  // Fallback
  return { key, label, icon: Layers, value: raw, fullValue: raw };
}

interface ProductSpecBadgesProps {
  specifications?: Record<string, unknown> | null;
  maxItems?: number;
  productName?: string;
}

const CURSOR_OFFSET = 16;
const VIEWPORT_PADDING = 12;

export function ProductSpecBadges({
  specifications,
  maxItems = 4,
  productName,
}: ProductSpecBadgesProps) {
  const [isHovered, setIsHovered] = useState(false);
  const tooltipRef = useRef<HTMLDivElement>(null);
  const pointerRef = useRef<{ x: number; y: number }>({ x: 0, y: 0 });

  const updateTooltipPosition = useCallback(
    (clientX: number, clientY: number) => {
      const el = tooltipRef.current;
      if (!el) return;

      const rect = el.getBoundingClientRect();
      const vw = window.innerWidth;
      const vh = window.innerHeight;

      let x = clientX + CURSOR_OFFSET;
      let y = clientY + CURSOR_OFFSET;

      // Flip to the left of the cursor if it would overflow the right edge
      if (x + rect.width + VIEWPORT_PADDING > vw) {
        x = Math.max(VIEWPORT_PADDING, clientX - rect.width - CURSOR_OFFSET);
      }

      // Shift upward if it would overflow the bottom edge
      if (y + rect.height + VIEWPORT_PADDING > vh) {
        y = Math.max(VIEWPORT_PADDING, vh - rect.height - VIEWPORT_PADDING);
      }

      el.style.transform = `translate3d(${Math.round(x)}px, ${Math.round(y)}px, 0)`;
    },
    [],
  );

  useLayoutEffect(() => {
    if (!isHovered) return;
    updateTooltipPosition(pointerRef.current.x, pointerRef.current.y);
  }, [isHovered, updateTooltipPosition]);

  useEffect(() => {
    if (!isHovered) return;

    const handleScroll = () => setIsHovered(false);
    window.addEventListener("scroll", handleScroll, {
      passive: true,
      capture: true,
    });

    return () => {
      window.removeEventListener("scroll", handleScroll, true);
    };
  }, [isHovered]);

  if (!specifications || typeof specifications !== "object") return null;

  const entries = Object.entries(specifications);
  if (entries.length === 0) return null;

  // Prioritize meaningful keys: RAM, Storage, CPU, Battery, Display, Sensor, ANC
  const priorityOrder = [
    "ram",
    "storage",
    "cpu",
    "display",
    "battery",
    "battery life",
    "sensor resolution",
    "anc",
    "connectivity",
    "stabilization",
  ];

  const sortedEntries = [...entries].sort(([a], [b]) => {
    const idxA = priorityOrder.indexOf(a.toLowerCase());
    const idxB = priorityOrder.indexOf(b.toLowerCase());
    const rankA = idxA === -1 ? 999 : idxA;
    const rankB = idxB === -1 ? 999 : idxB;
    return rankA - rankB;
  });

  const allItems: SpecItem[] = [];
  for (const [k, v] of sortedEntries) {
    const item = getSpecItem(k, v);
    if (item) {
      allItems.push(item);
    }
  }

  if (allItems.length === 0) return null;

  const badgeItems = allItems.slice(0, maxItems);

  const handleMouseEnter = (e: React.MouseEvent<HTMLDivElement>) => {
    pointerRef.current = { x: e.clientX, y: e.clientY };
    setIsHovered(true);
  };

  const handleMouseMove = (e: React.MouseEvent<HTMLDivElement>) => {
    pointerRef.current = { x: e.clientX, y: e.clientY };
    updateTooltipPosition(e.clientX, e.clientY);
  };

  const handleMouseLeave = () => {
    setIsHovered(false);
  };

  return (
    <>
      <div
        onMouseEnter={handleMouseEnter}
        onMouseMove={handleMouseMove}
        onMouseLeave={handleMouseLeave}
        className="relative z-10 bg-[#F5F5F5] hover:bg-[#EBF6FA] transition-colors rounded-[6px] px-2 py-1.5 mt-2 grid grid-cols-2 gap-x-2 gap-y-1 cursor-help"
      >
        {badgeItems.map((item) => {
          const IconComponent = item.icon;
          return (
            <div
              key={item.key}
              className="flex items-center gap-1 min-w-0 text-[11px] leading-[15px] font-medium text-[#525252]"
            >
              <IconComponent className="w-3 h-3 text-[#737373] shrink-0" />
              <span className="truncate">{item.value}</span>
            </div>
          );
        })}
      </div>

      {isHovered &&
        typeof document !== "undefined" &&
        createPortal(
          <div
            ref={tooltipRef}
            role="tooltip"
            style={{ left: 0, top: 0 }}
            className="fixed z-50 pointer-events-none  bg-white rounded-lg border border-[#DCE8ED] shadow-[0_14px_34px_rgba(15,23,42,0.16)] overflow-hidden will-change-transform"
          >
            <div className="max-h-80 overflow-hidden divide-y divide-[#F0F0F0]">
              {allItems.map((item, idx) => {
                return (
                  <div
                    key={item.key}
                    className={`px-3.5 py-2 grid items-start text-xs ${
                      idx % 2 === 1 ? "bg-[#FAFAFA]" : "bg-white"
                    }`}
                  >
                    <div className=" text-[#262626] font-semibold wrap-break-word leading-snug">
                      {item.fullValue}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}
