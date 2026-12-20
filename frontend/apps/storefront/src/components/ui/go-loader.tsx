"use client";

import React, { useEffect, useRef, useState } from "react";

interface GoLoaderProps {
  /** Width of the animated GO SVG logo in pixels. Defaults to 160 for inline panels. */
  width?: number;
  /** Triggers the fly-right exit swoosh animation when true. */
  exiting?: boolean;
  /** Accessible status label announced to screen readers. */
  label?: string;
  className?: string;
}

export function GoLoader({
  width = 160,
  exiting = false,
  label = "Loading",
  className = "",
}: GoLoaderProps) {
  return (
    <div
      role="status"
      aria-live="polite"
      aria-label={label}
      className={`inline-flex flex-col items-center justify-center ${className}`}
    >
      <div className={`go-logo-box ${exiting ? "is-exiting" : "is-loading"}`}>
        <svg
          width={width}
          viewBox="0 0 260 96"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          style={{ overflow: "visible" }}
          aria-hidden="true"
        >
          <g fill="#00ADD8">
            <rect className="l1" x="14" y="25" width="46" height="8.5" rx="4.25" />
            <rect className="l2" x="4" y="43.5" width="52" height="8.5" rx="4.25" />
            <rect className="l3" x="20" y="62" width="38" height="8.5" rx="4.25" />
          </g>
          <g transform="skewX(-12) translate(16, 0)" fill="#00ADD8">
            <path d="M107.5 14C87.2 14 72 28.6 72 48C72 67.4 86.8 82 106.8 82C125.6 82 138.8 69.8 140.2 50.8L140.5 44.5H107.5V56.8H124.2C122.4 64.5 115.8 69.2 107.2 69.2C94.8 69.2 86.8 60.4 86.8 48C86.8 35.6 95.1 26.8 107.8 26.8C115.6 26.8 121.6 30.1 125.2 35.8L137.4 28.2C131.4 19.2 121.1 14 107.5 14Z" />
            <path
              fillRule="evenodd"
              clipRule="evenodd"
              d="M184 14C163.6 14 148.5 28.6 148.5 48C148.5 67.4 163.6 82 184 82C204.4 82 219.5 67.4 219.5 48C219.5 28.6 204.4 14 184 14ZM184 26.8C171.6 26.8 163.3 35.6 163.3 48C163.3 60.4 171.6 69.2 184 69.2C196.4 69.2 204.7 60.4 204.7 48C204.7 35.6 196.4 26.8 184 26.8Z"
            />
          </g>
        </svg>
      </div>
      <span className="sr-only">{label}</span>
    </div>
  );
}

interface GoPreloaderProps {
  /** Keeps the overlay visible while true; plays the fly-right exit swoosh once false. */
  loading: boolean;
  /** Light background by default to match Storefront; set true for #0f172a dark backdrop. */
  dark?: boolean;
  /** Fullscreen fixed overlay (default) or scoped panel overlay inside a relative parent. */
  mode?: "fullscreen" | "panel";
  /** Minimum time (ms) to keep loading state before swoosh exit so quick loads remain visible. */
  minDurationMs?: number;
  width?: number;
  label?: string;
}

export function GoPreloader({
  loading,
  dark = false,
  mode = "fullscreen",
  minDurationMs = 220,
  width,
  label = "Loading",
}: GoPreloaderProps) {
  const [phase, setPhase] = useState<"idle" | "exiting" | "fading" | "done">(
    loading ? "idle" : "done",
  );
  const startedAtRef = useRef<number | null>(null);

  useEffect(() => {
    if (loading) {
      startedAtRef.current = Date.now();
      return;
    }

    const elapsed =
      startedAtRef.current !== null ? Date.now() - startedAtRef.current : 0;
    const waitBeforeExit = Math.max(0, minDurationMs - elapsed);

    const exitTimer = setTimeout(() => {
      setPhase("exiting");
    }, waitBeforeExit);

    const fadeTimer = setTimeout(() => {
      setPhase("fading");
    }, waitBeforeExit + 260);

    const doneTimer = setTimeout(() => {
      setPhase("done");
    }, waitBeforeExit + 560);

    return () => {
      clearTimeout(exitTimer);
      clearTimeout(fadeTimer);
      clearTimeout(doneTimer);
    };
  }, [loading, minDurationMs]);

  const effectivePhase = loading ? "idle" : phase;
  if (effectivePhase === "done") return null;

  const isExiting = effectivePhase === "exiting" || effectivePhase === "fading";
  const isFading = effectivePhase === "fading";
  const logoWidth = width ?? (mode === "fullscreen" ? 220 : 165);

  if (mode === "panel") {
    return (
      <div
        className={`absolute inset-0 z-30 flex items-center justify-center rounded-md overflow-hidden transition-opacity duration-300 ${
          dark ? "bg-[#0f172a]" : "bg-white/95"
        } ${isFading ? "opacity-0 pointer-events-none" : "opacity-100"}`}
      >
        <GoLoader width={logoWidth} exiting={isExiting} label={label} />
      </div>
    );
  }

  return (
    <div
      className={`go-preloader ${isFading ? "is-hidden" : ""} ${
        dark ? "bg-[#0f172a]" : "bg-white"
      }`}
    >
      <GoLoader width={logoWidth} exiting={isExiting} label={label} />
    </div>
  );
}

/** Site-wide initial load preloader that swooshes away as soon as the page is ready. */
export function SitePreloader() {
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const finish = () => setLoading(false);

    if (document.readyState === "complete") {
      finish();
      return;
    }

    window.addEventListener("load", finish, { once: true });
    // Safety cap so slow third-party resources never hold the screen.
    const safetyTimer = setTimeout(finish, 1200);

    return () => {
      window.removeEventListener("load", finish);
      clearTimeout(safetyTimer);
    };
  }, []);

  return <GoPreloader loading={loading} minDurationMs={180} label="Loading GOshop" />;
}
