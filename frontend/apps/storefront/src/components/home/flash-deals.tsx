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

const PAGE_SIZE = 4;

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
      className="w-full max-w-7xl mx-auto px-4 sm:px-6 mt-1 mb-12 sm:mb-16"
    >
      <div className="w-full bg-gradient-to-r from-white via-slate-50/80 to-white border-2 border-[#F26522]/20 rounded-md p-6 sm:p-8 shadow-sm">
        {/* Header with server-synced countdown */}
        <div className="flex flex-col md:flex-row items-start md:items-center justify-between gap-4 pb-6 border-b border-slate-200/80">
          <div className="flex items-center gap-3">
            <div className="w-11 h-11 rounded-xl bg-[#F26522] text-white flex items-center justify-center shadow-md shrink-0">
              <Zap className="w-6 h-6 fill-white text-white" />
            </div>
            <div>
              <div className="flex items-center gap-2 flex-wrap">
                <h2 className="text-xl sm:text-2xl font-extrabold text-slate-900 uppercase tracking-tight font-heading">
                  {campaign.title}
                </h2>
                <span className="inline-flex items-center gap-1 text-[11px] font-bold uppercase tracking-wider px-2 py-0.5 rounded bg-[#F26522]/10 text-[#F26522]">
                  Flash Sale
                </span>
              </div>
              <p className="text-xs sm:text-sm text-slate-500 font-body mt-0.5">
                Limited-time slots reserved at checkout. Coupons do not apply to
                flash sale items.
              </p>
            </div>
          </div>

          {/* Dynamic Countdown Clock + Optional Pagination */}
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-2 bg-[#071F2C] text-white px-4 py-2 rounded-lg shadow-xs font-body">
              {timeLeft.ended ? (
                <span className="text-xs font-extrabold uppercase tracking-wider text-rose-400">
                  Ended
                </span>
              ) : (
                <>
                  <span className="text-[11px] font-bold text-[#E0F7FC] mr-1 uppercase tracking-wider">
                    <span className="sr-only">Flash sale ends in </span>
                    <span aria-hidden="true">ENDS IN:</span>
                  </span>
                  <div
                    className="flex items-center gap-1.5 font-bold text-sm font-heading"
                    suppressHydrationWarning
                  >
                    <span className="bg-white/10 px-2 py-1 rounded text-[#00ADD8]">
                      {pad(timeLeft.hours)}
                    </span>
                    <span aria-hidden="true">:</span>
                    <span className="bg-white/10 px-2 py-1 rounded text-[#00ADD8]">
                      {pad(timeLeft.minutes)}
                    </span>
                    <span aria-hidden="true">:</span>
                    <span className="bg-[#F26522] px-2 py-1 rounded text-white">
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
                  className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-700 shadow-xs transition-colors hover:border-[#F26522]/50 hover:text-[#F26522] disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                >
                  <ChevronLeft className="h-4 w-4" />
                </button>
                <span className="min-w-[3.25rem] text-center text-xs font-bold tabular-nums text-slate-600 font-heading">
                  {safePage + 1} / {totalPages}
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setPage((p) => Math.min(totalPages - 1, p + 1))
                  }
                  disabled={safePage >= totalPages - 1}
                  aria-label="Next flash deals"
                  className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-700 shadow-xs transition-colors hover:border-[#F26522]/50 hover:text-[#F26522] disabled:cursor-not-allowed disabled:opacity-40 cursor-pointer"
                >
                  <ChevronRight className="h-4 w-4" />
                </button>
              </div>
            )}
          </div>
        </div>

        {/* Flash Sale Items Grid */}
        <div className="w-full grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-5 pt-6">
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
                ? Math.max(0, Math.min(100, Math.round((sold / item.quota) * 100)))
                : 100;
            const isSoldOut = remaining <= 0 || timeLeft.ended;
            const href = item.variant_uuid
              ? `/products/${item.slug || item.product_uuid}?variant=${encodeURIComponent(item.variant_uuid)}`
              : `/products/${item.slug || item.product_uuid}`;

            return (
              <Link
                key={`${item.product_uuid}-${item.variant_uuid || "all"}`}
                href={href}
                className={`bg-white rounded-2xl p-4 border border-slate-200/90 hover:border-[#F26522]/50 hover:shadow-xl transition-all duration-300 flex flex-col justify-between group cursor-pointer ${
                  isSoldOut ? "opacity-75" : ""
                }`}
              >
                <div>
                  <div className="relative w-full aspect-square bg-slate-50 rounded-xl overflow-hidden mb-3.5 border border-slate-100">
                    {discountPercent > 0 && (
                      <span className="absolute top-2.5 left-2.5 bg-[#F26522] text-white text-[11px] font-black px-2 py-0.5 rounded-md z-10 shadow-xs font-heading">
                        -{discountPercent}%
                      </span>
                    )}
                    {isSoldOut && (
                      <div className="absolute inset-0 bg-slate-900/40 z-10 flex items-center justify-center">
                        <span className="bg-slate-900 text-white text-xs font-extrabold uppercase tracking-wider px-3 py-1 rounded-md">
                          {timeLeft.ended ? "Ended" : "Sold Out"}
                        </span>
                      </div>
                    )}
                    <Image
                      src={imageUrl}
                      alt={item.product_name}
                      fill
                      sizes="(max-width: 640px) 100vw, (max-width: 1024px) 50vw, 25vw"
                      className="object-cover"
                    />
                  </div>

                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[11px] font-bold text-[#F26522] uppercase tracking-wider font-heading">
                      Flash Deal
                    </span>
                    <span className="text-[10px] font-semibold text-slate-500">
                      Limit {item.per_user_limit}/customer
                    </span>
                  </div>
                  <h3 className="text-sm font-bold text-slate-900 line-clamp-1 group-hover:text-[#007D9C] transition-colors font-heading mt-0.5">
                    {item.product_name}
                  </h3>
                  <div className="flex items-baseline gap-2 mt-1.5">
                    <span className="text-base font-extrabold text-[#F26522] font-heading">
                      {formatCurrency(item.sale_price)}
                    </span>
                    {hasDiscount && (
                      <span className="text-xs text-slate-400 line-through font-body">
                        {formatCurrency(item.original_price)}
                      </span>
                    )}
                  </div>
                </div>

                {/* Live Quota Progress Bar */}
                <div className="mt-4 pt-3 border-t border-slate-100">
                  <div className="flex justify-between text-[11px] font-bold mb-1 font-heading">
                    <span
                      className={
                        remaining > 0
                          ? "text-[#F26522]"
                          : "text-slate-500 font-semibold"
                      }
                    >
                      {remaining > 0 ? `Only ${remaining} left` : "Sold out"}
                    </span>
                    <span className="text-slate-500">
                      Sold {sold} / {item.quota}
                    </span>
                  </div>
                  <div className="w-full h-2 bg-slate-100 rounded-full overflow-hidden">
                    <div
                      className="h-full bg-gradient-to-r from-[#00ADD8] to-[#F26522] rounded-full transition-all"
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
