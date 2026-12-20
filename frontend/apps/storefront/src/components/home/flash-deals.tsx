"use client";

import React, { useState, useEffect, useRef } from "react";
import Link from "next/link";
import Image from "next/image";
import { useRouter } from "next/navigation";
import { ChevronLeft, ChevronRight, Zap } from "lucide-react";
import type { ActiveFlashSale } from "@/lib/api-server";
import { formatCurrency } from "@/lib/format";
import { getImageUrl } from "@/lib/utils";

interface FlashDealsProps {
  campaign: ActiveFlashSale | null;
}

interface TimeParts {
  hours: number;
  minutes: number;
  seconds: number;
  ended: boolean;
}

function splitRemainingMs(ms: number): TimeParts {
  if (!Number.isFinite(ms) || ms <= 0) {
    return { hours: 0, minutes: 0, seconds: 0, ended: true };
  }
  const totalSeconds = Math.floor(ms / 1000);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  return { hours, minutes, seconds, ended: false };
}

const PAGE_SIZE = 5;

export function FlashDeals({ campaign }: FlashDealsProps) {
  const router = useRouter();
  const refreshedCampaignRef = useRef<string | null>(null);
  const [page, setPage] = useState(0);

  const initialRemainingMs = campaign
    ? new Date(campaign.ends_at).getTime() -
      new Date(campaign.server_time).getTime()
    : 0;

  const [timeLeft, setTimeLeft] = useState<TimeParts>(() =>
    splitRemainingMs(initialRemainingMs),
  );

  useEffect(() => {
    if (!campaign) return;

    const serverTimeMs = new Date(campaign.server_time).getTime();
    const endsAtMs = new Date(campaign.ends_at).getTime();
    // Compute server clock offset once on mount so local clock skew cannot distort the countdown.
    const offset = serverTimeMs - Date.now();

    const triggerRefreshOnce = () => {
      if (refreshedCampaignRef.current !== campaign.uuid) {
        refreshedCampaignRef.current = campaign.uuid;
        router.refresh();
      }
    };

    const tick = (): boolean => {
      const remainingMs = endsAtMs - (Date.now() + offset);
      const next = splitRemainingMs(remainingMs);
      setTimeLeft(next);
      if (next.ended) {
        triggerRefreshOnce();
        return true;
      }
      return false;
    };

    if (tick()) {
      return;
    }

    const timer = setInterval(() => {
      if (tick()) {
        clearInterval(timer);
      }
    }, 1000);

    return () => clearInterval(timer);
  }, [campaign, router]);

  if (!campaign || !campaign.items || campaign.items.length === 0) {
    return null;
  }

  const pad = (n: number) => n.toString().padStart(2, "0");
  const totalPages = Math.ceil(campaign.items.length / PAGE_SIZE);
  const safePage = Math.min(page, Math.max(0, totalPages - 1));
  const visibleItems = campaign.items.slice(
    safePage * PAGE_SIZE,
    (safePage + 1) * PAGE_SIZE,
  );

  return (
    <section
      id="deals"
      aria-label="Flash Sale"
      className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4"
    >
      <div className="w-full bg-[#005B73] rounded-md p-4 sm:p-5">
        {/* Header with server-synced countdown & pagination */}
        <div className="flex flex-col md:flex-row items-start md:items-center justify-between gap-3 pb-4">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h2 className="text-xl sm:text-2xl font-bold text-white uppercase tracking-tight font-heading leading-tight">
              {campaign.title}
            </h2>
          </div>

          {/* Dynamic Countdown Clock + Optional Pagination */}
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="flex items-center gap-2 bg-[#071F2C]/90 text-white px-3 py-1.5 rounded-lg font-body">
              {timeLeft.ended ? (
                <span className="text-xs font-bold uppercase text-rose-300">
                  Ended
                </span>
              ) : (
                <>
                  <span className="text-xs font-semibold text-[#CCF2FB] uppercase">
                    <span className="sr-only">Flash sale ends in </span>
                    <span aria-hidden="true">Ends in</span>
                  </span>
                  <div
                    className="flex items-center gap-1 font-medium text-sm sm:text-base tabular-nums font-heading"
                    suppressHydrationWarning
                  >
                    <span className="bg-white/15 px-1.5 py-0.5 rounded-[4px] text-[#7CE7FF]">
                      {pad(timeLeft.hours)}
                    </span>
                    <span aria-hidden="true">:</span>
                    <span className="bg-white/15 px-1.5 py-0.5 rounded-[4px] text-[#7CE7FF]">
                      {pad(timeLeft.minutes)}
                    </span>
                    <span aria-hidden="true">:</span>
                    <span className="bg-[#F26522] px-1.5 py-0.5 rounded-[4px] text-white">
                      {pad(timeLeft.seconds)}
                    </span>
                  </div>
                </>
              )}
            </div>

            {totalPages > 1 && (
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setPage((p) => Math.max(0, p - 1))}
                  disabled={safePage === 0}
                  aria-label="Previous flash deals"
                  className="inline-flex h-8 w-8 items-center justify-center rounded-full bg-white/15 text-white transition-colors hover:bg-white/25 disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                >
                  <ChevronLeft className="h-4 w-4" />
                </button>
                <span className="min-w-[2.75rem] text-center text-xs font-semibold tabular-nums text-white/90 font-heading">
                  {safePage + 1} / {totalPages}
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setPage((p) => Math.min(totalPages - 1, p + 1))
                  }
                  disabled={safePage >= totalPages - 1}
                  aria-label="Next flash deals"
                  className="inline-flex h-8 w-8 items-center justify-center rounded-full bg-white/15 text-white transition-colors hover:bg-white/25 disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                >
                  <ChevronRight className="h-4 w-4" />
                </button>
              </div>
            )}
          </div>
        </div>

        {/* Fixed 5-column compact Flash Sale Grid (never shrinks when < 5 items) */}
        <div className="w-full grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2.5 sm:gap-3">
          {visibleItems.map((item) => {
            const hasDiscount =
              item.original_price > 0 && item.sale_price < item.original_price;
            const discountPercent = hasDiscount
              ? Math.round(
                  ((item.original_price - item.sale_price) /
                    item.original_price) *
                    100,
                )
              : 0;
            const imageUrl = getImageUrl(
              item.image_url ||
                "https://images.unsplash.com/photo-1550009158-9ebf69173e03?w=800",
            );
            const remaining = Math.max(0, item.remaining);
            const sold = Math.max(0, item.quota - remaining);
            const soldPercent =
              item.quota > 0
                ? Math.max(
                    0,
                    Math.min(100, Math.round((sold / item.quota) * 100)),
                  )
                : 100;
            const isSoldOut = remaining <= 0 || timeLeft.ended;
            const href = item.variant_uuid
              ? `/products/${item.slug || item.product_uuid}?variant=${encodeURIComponent(item.variant_uuid)}`
              : `/products/${item.slug || item.product_uuid}`;

            return (
              <Link
                key={`${item.product_uuid}-${item.variant_uuid || "all"}`}
                href={href}
                className={`bg-white rounded-md p-2.5 sm:p-3 border border-transparent hover:border-[#F26522]/60 transition-colors flex flex-col justify-between group cursor-pointer ${
                  isSoldOut ? "opacity-75" : ""
                }`}
              >
                <div>
                  <div className="relative w-full aspect-[4/3] bg-[#FAFAFA] rounded-[6px] overflow-hidden mb-2">
                    {isSoldOut && (
                      <div className="absolute inset-0 bg-slate-900/45 z-10 flex items-center justify-center">
                        <span className="bg-slate-900 text-white text-sm font-bold uppercase px-2.5 py-1 rounded-[4px]">
                          {timeLeft.ended ? "Ended" : "Sold Out"}
                        </span>
                      </div>
                    )}
                    <Image
                      src={imageUrl}
                      alt={item.product_name}
                      fill
                      sizes="(max-width: 640px) 50vw, (max-width: 1024px) 33vw, 20vw"
                      className="object-contain p-1.5"
                    />
                  </div>

                  <h3 className="text-sm leading-[20px] font-semibold text-[#262626] line-clamp-2 group-hover:text-[#007D9C] transition-colors font-heading min-h-[2.5rem]">
                    {item.product_name}
                  </h3>

                  <div className="mt-1.5 flex flex-col">
                    <span className="text-base sm:text-lg font-bold text-[#F26522] font-heading">
                      {formatCurrency(item.sale_price)}
                    </span>
                    {hasDiscount && (
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className="text-[13px] text-[#737373] line-through font-body truncate">
                          {formatCurrency(item.original_price)}
                        </span>
                        {discountPercent > 0 && (
                          <span className="text-xs font-bold text-[#262626] font-heading shrink-0">
                            -{discountPercent}%
                          </span>
                        )}
                      </div>
                    )}
                  </div>
                </div>

                {/* Compact Live Quota Progress Bar */}
                <div className="mt-2.5 pt-2 border-t border-[#F0F0F0]">
                  <div className="flex justify-between text-xs font-medium mb-1 font-body">
                    <span
                      className={
                        remaining > 0
                          ? "text-[#D94A00] font-semibold"
                          : "text-[#737373]"
                      }
                    >
                      {remaining > 0 ? `${remaining} left` : "Sold out"}
                    </span>
                    <span className="text-[#737373] tabular-nums">
                      {sold}/{item.quota}
                    </span>
                  </div>
                  <div className="w-full h-1.5 bg-[#FFF0E8] rounded-full overflow-hidden">
                    <div
                      className="h-full bg-[#F26522] rounded-full transition-[width] duration-300"
                      style={{ width: `${soldPercent}%` }}
                    />
                  </div>
                </div>
              </Link>
            );
          })}
        </div>
      </div>
    </section>
  );
}
