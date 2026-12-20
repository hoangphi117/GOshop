"use client";

import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useState,
  useSyncExternalStore,
} from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import useEmblaCarousel from "embla-carousel-react";
import Autoplay from "embla-carousel-autoplay";
import { ChevronLeft, ChevronRight, Truck } from "lucide-react";
import { authFetch } from "@/lib/api";
import type { Product } from "@/lib/api-server";
import {
  deviceIntentAllowed,
  deviceIntentRevision,
  subscribeDeviceIntent,
} from "@/lib/device-intent";
import { shelfLabels } from "@/lib/shelf-labels";
import { useMounted } from "@/hooks/use-mounted";
import { ProductCard } from "@/components/product/product-card";

/**
 * The shelf shape returned by GET /api/v1/recommendations/personalized.
 *
 * source is the server's own label: "personalized" when the 90-day profile was
 * deep enough to rank, "personalized_session" when it ranked the visitor's
 * current browsing pass instead, "trending" when today's sales answered, and
 * otherwise the fallback's name ("orders" / "fallback_rating"). The heading
 * follows it — see shelfLabels — because a crowd row is never presented as a
 * personal one.
 */
interface Shelf {
  source: string;
  items: Product[];
}

const options = {
  staleTime: 60_000,
  refetchOnWindowFocus: false,
};

/**
 * Client fetch, used when the browser decides the shelf is its own business.
 *
 * The flag cannot be read during SSR — it lives in localStorage — so this
 * section fetches the shelf itself in that case.
 *
 * `tier=crowd` is how a blocked device asks for a crowd row while keeping its
 * anon cookie, which is deliberate: the cookie is this browser's search history
 * and must survive a logout, but a logged-out device must not be ranked by it.
 * Without the cookie the service answers the same way, which is why the flag is
 * about intent rather than about data.
 */
async function fetchShelf(
  limit: number,
  crowd: boolean,
  tier?: string,
): Promise<Shelf | null> {
  const params = new URLSearchParams({ limit: String(limit) });
  if (tier) {
    params.set("tier", tier);
  } else if (crowd) {
    params.set("tier", "crowd");
  }
  const res = await authFetch(
    `/api/v1/recommendations/personalized?${params.toString()}`,
  );
  if (!res.ok) return null;
  const json = await res.json();
  const data = json?.data;
  if (!data || !Array.isArray(data.items)) return null;
  return { source: data.source ?? "", items: data.items };
}

/** True when the source names a tier that ranked this visitor's own history. */
function isPersonalSource(source: string | undefined): boolean {
  return source === "personalized" || source === "personalized_session";
}

/**
 * The currently showing items: the API answered, or else the server-rendered
 * shelf. A populated shelf always beats the fallback, otherwise the personalized
 * one that arrives later would be replaced by generic best sellers when it
 * happens to be shorter than the fallback.
 */
function currentShelf(
  shelf: Shelf | null | undefined,
  initial: Shelf | null,
): Shelf | null {
  if (shelf && shelf.items.length > 0) return shelf;
  if (initial && initial.items.length > 0) return initial;
  return null;
}

/**
 * True when a shelf may be built from this device's history.
 *
 * A blocked device also ignores a personal shelf that is still in the query
 * cache: the cached copy is exactly what a logout has to stop showing, and
 * TanStack would otherwise hand it back before the crowd refetch lands.
 */
function usable(
  shelf: Shelf | null | undefined,
  allowed: boolean,
): Shelf | null {
  if (!shelf) return null;
  if (!allowed && isPersonalSource(shelf.source)) return null;
  return shelf;
}

function SkeletonCard() {
  return (
    <div className="shrink-0 flex-[0_0_calc((100%-12px)/2)] sm:flex-[0_0_calc((100%-24px)/3)] md:flex-[0_0_calc((100%-36px)/4)] lg:flex-[0_0_calc((100%-48px)/5)] min-w-0 rounded-lg bg-white border border-[#ECECEC] p-3 animate-pulse">
      <div className="aspect-[4/3] w-full rounded-[6px] bg-[#F5F5F5] mb-2.5" />
      <div className="h-3 w-full bg-[#F5F5F5] rounded mb-1.5" />
      <div className="h-3 w-2/3 bg-[#F5F5F5] rounded mb-2.5" />
      <div className="h-10 w-full bg-[#F5F5F5] rounded mb-2.5" />
      <div className="h-4 w-1/2 bg-[#F5F5F5] rounded" />
    </div>
  );
}

export interface ShelfSubcategoryLink {
  name: string;
  href: string;
}

interface RecommendationSectionProps {
  /** Server-rendered shelf, so the first paint is never empty. */
  initialShelf?: Shelf | null;
  limit?: number;
  /** Custom section title if overriding default shelfLabels */
  title?: string;
  /** Custom kicker/eyebrow if overriding default shelfLabels */
  eyebrow?: string;
  /** Custom subtitle */
  subtitle?: string;
  /** Link for 'See all' */
  seeAllHref?: string;
  /** Optional inline value prop next to heading (e.g. "1-to-1 Warranty Exchange") */
  highlightPerk?: string;
  /** Optional subcategory quick-filter pills shown in the shelf header */
  subcategories?: ShelfSubcategoryLink[];
  /** If true, disables client refetch for personalized vector centroid */
  isStatic?: boolean;
  /** Enable/disable carousel autoplay (defaults to false for static category shelves) */
  autoplay?: boolean;
  /** Optional tier override ('trending', 'personal', 'crowd') */
  tier?: string;
}

export function RecommendationSection({
  initialShelf = null,
  limit = 12,
  title,
  subtitle,
  seeAllHref = "/recommendations",
  highlightPerk,
  subcategories = [],
  isStatic = false,
  autoplay,
  tier,
}: RecommendationSectionProps) {
  const headingId = useId();
  // The anonymous cookie is HttpOnly and minted by proxy, so the SSR pass
  // already personalizes; this refetch only catches a profile that changed
  // after the server rendered (e.g. the previous page recorded a view).
  const mounted = useMounted();

  // False after a logout on this device: the cookie is still there, so an
  // honest answer has to come from the client, which can read the flag. Reading
  // it only after mount keeps the server shelf on the first paint instead of
  // rendering a different DOM than the one that was hydrated.
  //
  // Deliberately not in an effect: `mounted` flips on the same first client
  // render, so deriving the answer there avoids a second pass that would
  // briefly paint the personal row and then drop it. The revision subscribes
  // to logout/sign-in so a page that is already painted — and TanStack's cache
  // still holding the personal shelf — drops the row without a reload.
  const revision = useSyncExternalStore(
    subscribeDeviceIntent,
    deviceIntentRevision,
    deviceIntentRevision,
  );
  // One read per revision: store the flag itself, not a call, so the query key
  // and the gate agree and a blocked device refetches instead of reusing the
  // personal shelf it is still holding.
  const allowedFlag = useMemo(
    () => (mounted ? deviceIntentAllowed() : true),
    // revision is the re-read trigger; the store is the source.
    [mounted, revision], // eslint-disable-line react-hooks/exhaustive-deps
  );

  const { data } = useQuery({
    // The tier is part of the key: a blocked device and a guest reader ask the
    // server different questions now (`tier=crowd` vs. the device's own
    // history), so their answers must not share a cache entry.
    queryKey: [
      "recommendations",
      isStatic ? "static" : "personalized",
      limit,
      tier || (allowedFlag ? "personal" : "crowd"),
    ],
    queryFn: () =>
      isStatic
        ? Promise.resolve(initialShelf)
        : fetchShelf(limit, !allowedFlag, tier),
    // A blocked device must not seed from the server shelf: `initialData` makes
    // the query `success` and, with `staleTime`, *fresh*, so the crowd fetch
    // never ran and the request never appeared in the network panel. Only an
    // allowed device gets the SSR row as its starting point.
    initialData: isStatic
      ? (initialShelf ?? undefined)
      : allowedFlag
        ? (initialShelf ?? undefined)
        : undefined,
    enabled: isStatic ? false : mounted,
    ...options,
  });

  // Keep the last good shelf on screen. A failed or empty refetch must not
  // blank a section that already rendered — that is what made the shelf vanish
  // on reload.
  //
  // The fallback shelf is only offered to an allowed device. It was rendered
  // during an SSR pass that had this browser's anon cookie, so for a blocked
  // device it is the personal row under another name — and `currentShelf` would
  // hand it back as soon as the personal refetch is the one in flight. With no
  // fallback the skeleton shows until the crowd answer lands, which is the
  // honest state for a device that just signed out.
  const fallback = isStatic ? initialShelf : allowedFlag ? initialShelf : null;
  const shelf = isStatic
    ? initialShelf
    : usable(currentShelf(data, fallback), allowedFlag);
  const items = shelf?.items?.slice(0, limit) ?? [];
  const defaultLabels = shelfLabels(shelf?.source);
  const displayHeading = title ?? defaultLabels.heading;
  const displaySubtitle = subtitle ?? defaultLabels.subtitle;

  const shouldAutoplay = autoplay ?? !isStatic;
  const emblaPlugins = useMemo(
    () =>
      shouldAutoplay
        ? [
            Autoplay({
              delay: 5000,
              stopOnInteraction: false,
              stopOnMouseEnter: true,
            }),
          ]
        : [],
    [shouldAutoplay],
  );

  const [emblaRef, emblaApi] = useEmblaCarousel(
    { align: "start", containScroll: "trimSnaps", dragFree: false },
    emblaPlugins,
  );
  const [canPrev, setCanPrev] = useState(false);
  const [canNext, setCanNext] = useState(false);

  const syncButtons = useCallback(
    (api = emblaApi) => {
      if (!api) return;
      setCanPrev(api.canScrollPrev());
      setCanNext(api.canScrollNext());
    },
    [emblaApi],
  );

  useEffect(() => {
    if (!emblaApi) return;
    const sync = () => syncButtons(emblaApi);
    emblaApi.on("select", sync);
    emblaApi.on("reInit", sync);
    // Read the initial position after the first layout pass.
    requestAnimationFrame(sync);
  }, [emblaApi, syncButtons]);

  if (items.length === 0) {
    // A blocked device paints skeletons for exactly as long as its client
    // refetch takes, then the crowd row replaces them — the same as any first
    // load. Worst case (the refetch fails) the section renders nothing, which
    // is still honest, unlike the personal row it just replaced.
    //
    // The heading is *not* withheld. Without it the section reads as a generic
    // grey loader, which is exactly how a blocked shelf looked like a broken
    // one. It shows the crowd heading instead: that is what is about to arrive
    // from a blocked device, and it is already true on the first paint of a
    // visitor with no history.
    const pending = shelfLabels("orders");
    return (
      <section
        aria-labelledby={headingId}
        className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4"
      >
        <div className="bg-white rounded-[10px] p-4 sm:p-5">
          <div className="flex flex-wrap items-baseline justify-between gap-2 mb-4">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
              <h2
                id={headingId}
                className="text-xl md:text-2xl font-medium text-[#262626] tracking-tight font-heading"
              >
                {title ?? pending.heading}
              </h2>
              <p className="text-sm text-[#737373] font-body">
                {subtitle ?? pending.subtitle}
              </p>
            </div>
          </div>
          <div className="flex gap-3 overflow-hidden">
            {Array.from({ length: 5 }).map((_, i) => (
              <SkeletonCard key={i} />
            ))}
          </div>
        </div>
      </section>
    );
  }

  return (
    <section
      aria-labelledby={headingId}
      className="w-full max-w-7xl mx-auto px-4 sm:px-6 mb-4"
    >
      <div className="bg-white rounded-md p-4 sm:p-5">
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-2.5 mb-4">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 min-w-0">
            <h2
              id={headingId}
              className="text-xl md:text-2xl font-medium text-[#262626] tracking-tight font-heading shrink-0"
            >
              {displayHeading}
            </h2>
            {highlightPerk ? (
              <>
                <span
                  className="hidden sm:inline-block h-5 w-px bg-[#D4D4D4] shrink-0"
                  aria-hidden="true"
                />
                <span className="inline-flex items-center gap-1.5 text-sm font-normal text-[#262626] font-body">
                  <Truck
                    className="w-4 h-4 text-[#007D9C] shrink-0"
                    aria-hidden="true"
                  />
                  <span>{highlightPerk}</span>
                </span>
              </>
            ) : displaySubtitle ? (
              <p className="text-sm text-[#737373] font-body truncate">
                {displaySubtitle}
              </p>
            ) : null}
          </div>

          <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar shrink-0">
            {subcategories.slice(0, 5).map((sub) => (
              <Link
                key={sub.href}
                href={sub.href}
                className="px-3 py-1 rounded-[6px]  text-[#262626] hover:text-[#007D9C] text-xs font-medium whitespace-nowrap transition-colors font-heading shrink-0"
              >
                {sub.name}
              </Link>
            ))}
            <Link
              href={seeAllHref}
              className="shrink-0 inline-flex items-center gap-0.5 pl-1.5 text-lg font-semibold text-[#007D9C] hover:text-[#00637C] transition-colors font-heading whitespace-nowrap"
            >
              <span>See all</span>
              <ChevronRight className="w-4 h-4" aria-hidden="true" />
            </Link>
          </div>
        </div>

        <div className="relative group/carousel">
          <button
            type="button"
            onClick={() => emblaApi?.scrollPrev()}
            disabled={!canPrev}
            aria-label={`Scroll ${displayHeading} left`}
            className="hidden sm:flex absolute left-0 top-1/2 -translate-y-1/2 -translate-x-2.5 z-20 w-9 h-9 rounded-full bg-white border border-[#E5E5E5] shadow-md text-[#525252] hover:border-[#007D9C] hover:text-[#007D9C] disabled:opacity-0 disabled:pointer-events-none items-center justify-center transition-colors cursor-pointer"
          >
            <ChevronLeft className="w-5 h-5" aria-hidden="true" />
          </button>

          {/* embla viewport: exact 5-up desktop / 4-up md / 3-up sm / 2-up mobile */}
          <div ref={emblaRef} className="overflow-hidden w-full">
            <div className="flex gap-3 touch-pan-y w-full">
              {items.map((product) => (
                <div
                  key={product.uuid}
                  className="flex-[0_0_calc((100%-12px)/2)] sm:flex-[0_0_calc((100%-24px)/3)] md:flex-[0_0_calc((100%-36px)/4)] lg:flex-[0_0_calc((100%-48px)/5)] min-w-0"
                >
                  <ProductCard product={product} />
                </div>
              ))}
            </div>
          </div>

          <button
            type="button"
            onClick={() => emblaApi?.scrollNext()}
            disabled={!canNext}
            aria-label={`Scroll ${displayHeading} right`}
            className="hidden sm:flex absolute right-0 top-1/2 -translate-y-1/2 translate-x-2.5 z-20 w-9 h-9 rounded-full bg-white border border-[#E5E5E5] shadow-md text-[#525252] hover:border-[#007D9C] hover:text-[#007D9C] disabled:opacity-0 disabled:pointer-events-none items-center justify-center transition-colors cursor-pointer"
          >
            <ChevronRight className="w-5 h-5" aria-hidden="true" />
          </button>
        </div>
      </div>
    </section>
  );
}
