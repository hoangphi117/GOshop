"use client";

import React, { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  findFlashSaleItem,
  type ActiveFlashSale,
  type Product,
  type Review,
  type ReviewSummary,
} from "@/lib/api-server";
import { formatCurrency } from "@/lib/format";
import { getImageUrl } from "@/lib/utils";
import { useCartStore } from "@/stores/cart-store";
import { useAuthStore } from "@/stores/auth-store";
import { ProductReviewsSection } from "@/components/review/product-reviews-section";
import {
  ShoppingCart,
  Package,
  Zap,
  ShieldCheck,
  Truck,
  RotateCcw,
  Plus,
  Minus,
  Star,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ZoomIn,
  X,
} from "lucide-react";
import { toast } from "sonner";

interface ProductDetailViewProps {
  product: Product;
  initialSummary?: ReviewSummary | null;
  initialReviews?: Review[];
  activeFlashSale?: ActiveFlashSale | null;
  initialVariantUuid?: string;
}

export function ProductDetailView({
  product,
  initialSummary,
  initialReviews,
  activeFlashSale,
  initialVariantUuid,
}: ProductDetailViewProps) {
  const router = useRouter();
  const { addItem, setBuyNowItem } = useCartStore();
  const { accessToken } = useAuthStore();
  const thumbStripRef = useRef<HTMLDivElement>(null);
  const mainBuyBoxRef = useRef<HTMLDivElement>(null);

  // Collect all available images
  const allImages = (
    product.images && product.images.length > 0
      ? product.images.map((img) => getImageUrl(img.image_url))
      : product.image_url
        ? [getImageUrl(product.image_url)]
        : []
  ).filter(Boolean);

  const [activeImageIndex, setActiveImageIndex] = useState(0);
  const [isLightboxOpen, setIsLightboxOpen] = useState(false);
  const [isDescExpanded, setIsDescExpanded] = useState(false);
  const [selectedVariantUuid, setSelectedVariantUuid] = useState<
    string | undefined
  >(() =>
    initialVariantUuid &&
    product.variants?.some((v) => v.uuid === initialVariantUuid)
      ? initialVariantUuid
      : undefined,
  );
  const [quantity, setQuantity] = useState(1);
  const [showStickyBuyBox, setShowStickyBuyBox] = useState(false);
  const [activeSection, setActiveSection] = useState<
    "overview" | "specs" | "reviews"
  >("overview");

  useEffect(() => {
    const target = mainBuyBoxRef.current;
    if (!target) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        // Show sticky mini buy box only after the user scrolls past the main buy box
        setShowStickyBuyBox(
          !entry.isIntersecting && entry.boundingClientRect.top < 120,
        );
      },
      { threshold: 0, rootMargin: "-116px 0px 0px 0px" },
    );
    observer.observe(target);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    if (!isLightboxOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setIsLightboxOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isLightboxOpen]);

  const scrollToSection = (
    id: string,
    tab: "overview" | "specs" | "reviews",
  ) => {
    setActiveSection(tab);
    const el = document.getElementById(id);
    if (el) {
      const top = el.getBoundingClientRect().top + window.scrollY - 170;
      window.scrollTo({ top, behavior: "smooth" });
    }
  };

  // Active variant logic: if user selects one, use it; otherwise fallback to base product
  const activeVariant = selectedVariantUuid
    ? product.variants?.find((v) => v.uuid === selectedVariantUuid)
    : undefined;

  const activeFlashItem = findFlashSaleItem(
    activeFlashSale,
    product.uuid,
    activeVariant?.uuid,
  );
  const regularPrice = activeVariant ? activeVariant.price : product.price;
  const currentPrice = activeFlashItem
    ? activeFlashItem.sale_price
    : regularPrice;
  const compareAtPrice =
    !activeFlashItem &&
    !activeVariant &&
    product.compare_at_price &&
    product.compare_at_price > regularPrice
      ? product.compare_at_price
      : undefined;
  const regularDiscountPercent = compareAtPrice
    ? Math.round(((compareAtPrice - regularPrice) / compareAtPrice) * 100)
    : 0;

  const currentStock = activeVariant
    ? (activeVariant.stock_quantity ?? product.stock)
    : product.stock;
  const isFlashSoldOut = Boolean(
    activeFlashItem && activeFlashItem.remaining <= 0,
  );
  const isInStock = currentStock > 0 && !isFlashSoldOut;
  const maxOrderQty = activeFlashItem
    ? Math.max(
        1,
        Math.min(
          currentStock || 1,
          Math.max(1, activeFlashItem.remaining),
          Math.max(1, activeFlashItem.per_user_limit),
        ),
      )
    : currentStock || 99;
  const effectiveQuantity = Math.max(1, Math.min(quantity, maxOrderQty));

  const flashDiscountPercent =
    activeFlashItem && regularPrice > activeFlashItem.sale_price
      ? Math.round(
          ((regularPrice - activeFlashItem.sale_price) / regularPrice) * 100,
        )
      : 0;

  const activeImage =
    (activeVariant?.image_url && getImageUrl(activeVariant.image_url)) ||
    allImages[activeImageIndex] ||
    "";

  const descriptionText =
    product.description ||
    "Experience top-tier quality and engineering with this authentic product from GOshop. Built for performance, durability, and a clean workspace setup.";
  const isLongDescription = descriptionText.length > 420;

  // Merge base product specifications with active variant attributes
  const mergedSpecs: Array<{
    key: string;
    value: string;
    isVariant?: boolean;
  }> = [];
  {
    const base = product.specifications || {};
    const variantAttrs = activeVariant?.attributes || {};

    for (const [k, v] of Object.entries(base)) {
      if (variantAttrs[k]) {
        mergedSpecs.push({ key: k, value: variantAttrs[k], isVariant: true });
      } else {
        mergedSpecs.push({ key: k, value: v, isVariant: false });
      }
    }

    for (const [k, v] of Object.entries(variantAttrs)) {
      if (!base[k]) {
        mergedSpecs.push({ key: k, value: v, isVariant: true });
      }
    }
  }

  const handleAddToCart = () => {
    if (!accessToken) {
      toast.error("Please sign in to add items to your cart.");
      const currentUrl =
        typeof window !== "undefined"
          ? window.location.pathname
          : `/products/${product.slug || product.uuid}`;
      router.push(`/login?redirect=${encodeURIComponent(currentUrl)}`);
      return;
    }

    if (!isInStock) {
      toast.error("This product or variant is currently out of stock");
      return;
    }

    addItem({
      productUuid: product.uuid,
      variantUuid: activeVariant?.uuid,
      variantTitle: activeVariant?.title,
      name: product.name,
      price: currentPrice,
      image: activeImage,
      quantity: effectiveQuantity,
      selectedSize:
        activeVariant?.size ||
        activeVariant?.attributes?.["Size"] ||
        activeVariant?.attributes?.["size"],
      selectedColor:
        activeVariant?.color ||
        activeVariant?.attributes?.["Color"] ||
        activeVariant?.attributes?.["color"],
      sku: activeVariant?.sku || product.sku,
      stockQuantity: currentStock,
    });

    toast.success(`Added ${effectiveQuantity} "${product.name}" to cart!`);
  };

  const handleBuyNow = () => {
    if (!accessToken) {
      toast.error("Please sign in to proceed to checkout.");
      const currentUrl =
        typeof window !== "undefined"
          ? window.location.pathname
          : `/products/${product.slug || product.uuid}`;
      router.push(`/login?redirect=${encodeURIComponent(currentUrl)}`);
      return;
    }

    if (!isInStock) {
      toast.error("This product or variant is currently out of stock");
      return;
    }

    const buyNowId = activeVariant?.uuid
      ? `${product.uuid}-${activeVariant.uuid}`
      : `${product.uuid}-${activeVariant?.size || "default"}-${activeVariant?.color || "default"}`;

    setBuyNowItem({
      id: buyNowId,
      productUuid: product.uuid,
      variantUuid: activeVariant?.uuid,
      variantTitle: activeVariant?.title,
      name: product.name,
      price: currentPrice,
      image: activeImage,
      quantity: effectiveQuantity,
      selectedSize:
        activeVariant?.size ||
        activeVariant?.attributes?.["Size"] ||
        activeVariant?.attributes?.["size"],
      selectedColor:
        activeVariant?.color ||
        activeVariant?.attributes?.["Color"] ||
        activeVariant?.attributes?.["color"],
      sku: activeVariant?.sku || product.sku,
      stockQuantity: currentStock,
      selected: true,
    });

    router.push("/checkout?buyNow=1");
  };

  const scrollThumbnails = (dir: "left" | "right") => {
    thumbStripRef.current?.scrollBy({
      left: dir === "left" ? -200 : 200,
      behavior: "smooth",
    });
  };

  const activeVariantLabel =
    activeVariant?.title ||
    activeVariant?.size ||
    activeVariant?.color ||
    "Default";

  return (
    <div className="space-y-4">
      {/* 1. Main Unified White PDP Card (Lazada pc-v2 2-column split) */}
      <section className="bg-white rounded-[10px] border border-[#ECECEC] p-4 sm:p-6">
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 lg:gap-8 items-start">
          {/* Left: Square Media Gallery (5 cols ~ 42%) */}
          <div className="lg:col-span-5 space-y-3">
            <div className="relative aspect-square w-full rounded-lg overflow-hidden bg-[#FAFAFA] border border-[#ECECEC] flex items-center justify-center p-4 group">
              {activeImage ? (
                <button
                  type="button"
                  onClick={() => setIsLightboxOpen(true)}
                  aria-label="Zoom product image"
                  className="relative w-full h-full flex items-center justify-center cursor-zoom-in"
                >
                  <img
                    src={activeImage}
                    alt={product.name}
                    fetchPriority="high"
                    loading="eager"
                    decoding="async"
                    className="w-full h-full object-contain"
                  />
                  <span className="absolute bottom-2 right-2 inline-flex items-center gap-1 px-2 py-1 rounded-[4px] bg-black/55 text-white text-sm font-medium opacity-0 group-hover:opacity-100 transition-opacity">
                    <ZoomIn className="w-3.5 h-3.5" aria-hidden="true" />
                    <span>Zoom</span>
                  </span>
                </button>
              ) : (
                <div className="flex flex-col items-center justify-center text-[#94A3B8] p-8">
                  <Package className="w-12 h-12 stroke-[1.5] text-[#CBD5E1] mb-2" />
                  <span className="text-xs font-semibold">
                    No Image Available
                  </span>
                </div>
              )}
            </div>

            {/* Horizontal Thumbnail Strip */}
            {allImages.length > 1 && (
              <div className="relative">
                {allImages.length > 5 && (
                  <button
                    type="button"
                    onClick={() => scrollThumbnails("left")}
                    aria-label="Scroll thumbnails left"
                    className="hidden sm:flex absolute left-0 top-1/2 -translate-y-1/2 -translate-x-2 z-10 w-7 h-7 rounded-full bg-white border border-[#E5E5E5] shadow-sm items-center justify-center text-[#525252] hover:text-[#007D9C] cursor-pointer"
                  >
                    <ChevronLeft className="w-4 h-4" />
                  </button>
                )}

                <div
                  ref={thumbStripRef}
                  className="flex items-center gap-2 overflow-x-auto no-scrollbar py-0.5"
                >
                  {allImages.map((imgUrl, idx) => (
                    <button
                      key={idx}
                      type="button"
                      onClick={() => setActiveImageIndex(idx)}
                      className={`relative w-16 h-16 shrink-0 rounded-[6px] overflow-hidden bg-white p-1 border transition-colors cursor-pointer ${
                        activeImageIndex === idx
                          ? "border-2 border-[#007D9C]"
                          : "border-[#E5E5E5] hover:border-[#007D9C]/50"
                      }`}
                      aria-label={`View image thumbnail ${idx + 1}`}
                    >
                      <img
                        src={imgUrl}
                        alt={`Thumbnail ${idx + 1}`}
                        className="w-full h-full object-contain"
                      />
                    </button>
                  ))}
                </div>

                {allImages.length > 5 && (
                  <button
                    type="button"
                    onClick={() => scrollThumbnails("right")}
                    aria-label="Scroll thumbnails right"
                    className="hidden sm:flex absolute right-0 top-1/2 -translate-y-1/2 translate-x-2 z-10 w-7 h-7 rounded-full bg-white border border-[#E5E5E5] shadow-sm items-center justify-center text-[#525252] hover:text-[#007D9C] cursor-pointer"
                  >
                    <ChevronRight className="w-4 h-4" />
                  </button>
                )}
              </div>
            )}
          </div>

          {/* Right: Buy Box + Inline Delivery & Warranty (7 cols ~ 58%) */}
          <div ref={mainBuyBoxRef} className="lg:col-span-7 space-y-4">
            {/* Category Badge + SKU + Title + Social Proof */}
            <div className="space-y-2">
              <div className="flex items-center justify-end">
                {(activeVariant?.sku || product.sku) && (
                  <span className="text-xs font-mono text-[#737373]">
                    SKU: {activeVariant?.sku || product.sku}
                  </span>
                )}
              </div>

              <h1 className="font-heading text-xl sm:text-[22px] font-semibold text-[#262626] leading-snug select-text">
                {product.name}
              </h1>

              <div className="flex items-center flex-wrap gap-3 text-xs text-[#737373]">
                <button
                  type="button"
                  onClick={() => scrollToSection("customer-reviews", "reviews")}
                  className="inline-flex items-center gap-1.5 hover:text-[#007D9C] transition-colors cursor-pointer"
                >
                  <span className="flex text-amber-500">
                    {[...Array(5)].map((_, i) => (
                      <Star
                        key={i}
                        className={`w-3.5 h-3.5 ${
                          i < Math.round(initialSummary?.avg_rating || 5)
                            ? "fill-amber-400 text-amber-400"
                            : "text-slate-200"
                        }`}
                      />
                    ))}
                  </span>
                  <span className="font-semibold text-[#262626]">
                    {initialSummary && initialSummary.avg_rating > 0
                      ? initialSummary.avg_rating.toFixed(1)
                      : "4.9"}
                  </span>
                  <span>({initialSummary?.total_reviews || 0} reviews)</span>
                </button>

                <span className="text-[#D4D4D4]" aria-hidden="true">
                  |
                </span>

                <span
                  className={`font-semibold ${
                    isInStock ? "text-black" : "text-rose-600"
                  }`}
                >
                  {isFlashSoldOut
                    ? "Flash Sale Sold Out"
                    : isInStock
                      ? `In Stock (${currentStock})`
                      : "Out of Stock"}
                </span>
              </div>
            </div>

            {/* Price Block (Hero focal point) */}
            {activeFlashItem ? (
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <span className="inline-flex items-center gap-1 text-[14px] font-bold uppercase px-2 py-0.5 rounded-[4px] bg-[#F26522] text-white">
                    Flash Sale
                  </span>
                  <span className="text-xs font-semibold text-[#9A3412]">
                    Limit {activeFlashItem.per_user_limit} per customer
                  </span>
                </div>
                <div className="flex items-baseline gap-2.5 flex-wrap">
                  <span className="font-heading text-2xl sm:text-[32px] font-semibold text-[#F26522] leading-tight">
                    {formatCurrency(activeFlashItem.sale_price)}
                  </span>
                  {regularPrice > activeFlashItem.sale_price && (
                    <span className="text-sm text-[#737373] line-through">
                      {formatCurrency(regularPrice)}
                    </span>
                  )}
                  {flashDiscountPercent > 0 && (
                    <span className="text-xs font-bold px-2 py-0.5 rounded-[4px] bg-[#FFF0E8] text-[#D94A00]">
                      -{flashDiscountPercent}%
                    </span>
                  )}
                </div>
                <div className="flex items-center justify-between gap-2 text-xs font-medium flex-wrap">
                  <span className="text-[#C2410C] font-semibold">
                    {activeFlashItem.remaining > 0
                      ? `Only ${activeFlashItem.remaining} of ${activeFlashItem.quota} flash slots left`
                      : "Flash sale slots sold out"}
                  </span>
                  <span className="text-[#737373]">
                    {activeFlashSale?.title}
                  </span>
                </div>
              </div>
            ) : (
              <div className="flex items-baseline gap-3 flex-wrap">
                <span
                  className={`font-heading text-2xl sm:text-[32px] font-semibold leading-tight ${
                    compareAtPrice ? "text-[#F26522]" : "text-[#007D9C]"
                  }`}
                >
                  {formatCurrency(currentPrice)}
                </span>
                {compareAtPrice && (
                  <>
                    <span className="text-sm text-[#737373] line-through">
                      {formatCurrency(compareAtPrice)}
                    </span>
                    <span className="text-xs font-bold px-2 py-0.5 rounded-[4px] bg-[#FFF0E8] text-[#D94A00]">
                      -{regularDiscountPercent}%
                    </span>
                  </>
                )}
              </div>
            )}

            {/* Inline Delivery & Return/Warranty Rows (Lazada pc-v2 pattern) */}
            <div className="divide-y divide-[#F0F0F0] border-y border-[#F0F0F0] text-xs">
              <div className="py-2.5 flex flex-col sm:flex-row sm:items-center gap-1.5 sm:gap-4">
                <span className="w-32 shrink-0 text-[#737373] font-medium">
                  Delivery
                </span>
                <div className="flex items-center gap-2 text-[#262626]">
                  <Truck className="w-4 h-4 text-[#007D9C] shrink-0" />
                  <span>
                    Nationwide GHN Express ·{" "}
                    <strong className="font-semibold">
                      Free shipping over 500,000₫
                    </strong>
                  </span>
                </div>
              </div>

              <div className="py-2.5 flex flex-col sm:flex-row sm:items-center gap-1.5 sm:gap-4">
                <span className="w-32 shrink-0 text-[#737373] font-medium">
                  Return &amp; Warranty
                </span>
                <div className="flex items-center flex-wrap gap-x-4 gap-y-1 text-[#262626]">
                  <span className="inline-flex items-center gap-1.5">
                    <ShieldCheck className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>100% Genuine</span>
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <RotateCcw className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>30-Day Free Returns</span>
                  </span>
                </div>
              </div>
            </div>

            {/* Hybrid Thumbnail + Text Variant Chips */}
            {product.variants && product.variants.length > 0 && (
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs text-[#737373] font-medium">
                    Option:{" "}
                    <strong className="text-[#262626] font-semibold">
                      {activeVariantLabel}
                    </strong>
                  </span>
                  {selectedVariantUuid && (
                    <button
                      type="button"
                      onClick={() => setSelectedVariantUuid(undefined)}
                      className="text-xs text-[#007D9C] hover:underline cursor-pointer"
                    >
                      Reset to Default
                    </button>
                  )}
                </div>

                <div className="flex flex-wrap gap-2 max-h-48 overflow-y-auto pr-1">
                  <button
                    type="button"
                    onClick={() => setSelectedVariantUuid(undefined)}
                    className={`flex items-center gap-2 px-2.5 py-1.5 rounded-[6px] border text-xs font-medium transition-colors cursor-pointer ${
                      !selectedVariantUuid
                        ? "border-[#007D9C] bg-[#E6F7FB]/70 text-[#00637C] font-semibold"
                        : "border-[#E5E5E5] hover:border-[#007D9C]/50 bg-white text-[#262626]"
                    }`}
                  >
                    {allImages[0] && (
                      <img
                        src={allImages[0]}
                        alt="Default"
                        className="w-6 h-6 rounded-[4px] object-contain border border-[#ECECEC] bg-white shrink-0"
                      />
                    )}
                    <span>Default</span>
                  </button>

                  {product.variants.map((variant) => {
                    const isSelected = variant.uuid === selectedVariantUuid;
                    const isVariantAvailable =
                      (variant.stock_quantity ?? product.stock) > 0;
                    const variantTitle =
                      variant.title ||
                      variant.size ||
                      variant.color ||
                      variant.sku ||
                      "Variant";
                    const variantImg = variant.image_url
                      ? getImageUrl(variant.image_url)
                      : allImages[0];

                    return (
                      <button
                        key={variant.uuid}
                        type="button"
                        disabled={!isVariantAvailable}
                        onClick={() =>
                          setSelectedVariantUuid(
                            isSelected ? undefined : variant.uuid,
                          )
                        }
                        className={`flex items-center gap-2 px-2.5 py-1.5 rounded-[6px] border text-xs font-medium transition-colors ${
                          isSelected
                            ? "border-[#007D9C] bg-[#E6F7FB]/70 text-[#00637C] font-semibold cursor-pointer"
                            : isVariantAvailable
                              ? "border-[#E5E5E5] hover:border-[#007D9C]/50 bg-white text-[#262626] cursor-pointer"
                              : "border-[#ECECEC] bg-[#FAFAFA] text-[#A3A3A3] opacity-60 cursor-not-allowed"
                        }`}
                      >
                        {variantImg && (
                          <img
                            src={variantImg}
                            alt={variantTitle}
                            className="w-6 h-6 rounded-[4px] object-contain border border-[#ECECEC] bg-white shrink-0"
                          />
                        )}
                        <span className="truncate max-w-[180px]">
                          {variantTitle}
                        </span>
                        {!isVariantAvailable && (
                          <span className="text-[10px] font-semibold text-rose-600">
                            (Sold out)
                          </span>
                        )}
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Quantity Stepper */}
            <div className="flex items-center gap-4 pt-1">
              <span className="w-20 shrink-0 text-xs text-[#737373] font-medium">
                Quantity
              </span>
              <div className="flex items-center border border-[#D4D4D4] rounded-[6px] h-9 bg-white">
                <button
                  type="button"
                  onClick={() =>
                    setQuantity(Math.max(1, effectiveQuantity - 1))
                  }
                  className="w-9 h-full flex items-center justify-center text-[#525252] hover:text-[#262626] hover:bg-[#F5F5F5] rounded-l-[6px] transition-colors cursor-pointer"
                  aria-label="Decrease quantity"
                >
                  <Minus className="w-3.5 h-3.5" />
                </button>
                <span className="w-10 h-full flex items-center justify-center text-sm font-semibold text-[#262626] border-x border-[#E5E5E5] tabular-nums">
                  {effectiveQuantity}
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setQuantity(Math.min(maxOrderQty, effectiveQuantity + 1))
                  }
                  className="w-9 h-full flex items-center justify-center text-[#525252] hover:text-[#262626] hover:bg-[#F5F5F5] rounded-r-[6px] transition-colors cursor-pointer"
                  aria-label="Increase quantity"
                >
                  <Plus className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>

            {/* Dual Equal-Width Primary CTAs (Lazada Buy Now + Add to Cart) */}
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
              <button
                type="button"
                onClick={handleBuyNow}
                disabled={!isInStock}
                className={`flex items-center justify-center gap-2 font-heading font-semibold text-base h-12 px-5 rounded-[6px] transition-colors ${
                  isInStock
                    ? "border border-[#007D9C] bg-white hover:bg-[#E6F7FB] text-[#007D9C] cursor-pointer"
                    : "border border-[#E5E5E5] bg-[#F5F5F5] text-[#A3A3A3] cursor-not-allowed"
                }`}
              >
                <Zap className="w-4 h-4" />
                <span>Buy Now</span>
              </button>

              <button
                type="button"
                onClick={handleAddToCart}
                disabled={!isInStock}
                className={`flex items-center justify-center gap-2 font-heading font-semibold text-base h-12 px-5 rounded-[6px] transition-colors ${
                  isInStock
                    ? "bg-[#C2410C] hover:bg-[#9A3412] text-white cursor-pointer"
                    : "bg-[#E5E5E5] text-[#A3A3A3] cursor-not-allowed"
                }`}
              >
                <ShoppingCart className="w-4 h-4" />
                <span>Add to Cart</span>
              </button>
            </div>
          </div>
        </div>
      </section>

      {/* 2. Sticky Section Jump Navigation */}
      <nav
        aria-label="Product detail sections"
        className="sticky top-[116px] z-20 bg-white rounded-[10px] border border-[#ECECEC] px-4 sm:px-6 flex items-center gap-6 overflow-x-auto no-scrollbar"
      >
        {[
          {
            id: "product-overview",
            key: "overview" as const,
            label: "Product Details",
          },
          {
            id: "product-specs",
            key: "specs" as const,
            label: "Specifications",
          },
          {
            id: "customer-reviews",
            key: "reviews" as const,
            label: `Reviews (${initialSummary?.total_reviews || 0})`,
          },
        ].map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => scrollToSection(item.id, item.key)}
            className={`py-3 text-sm font-semibold whitespace-nowrap border-b-2 transition-colors cursor-pointer font-heading ${
              activeSection === item.key
                ? "text-[#007D9C] border-[#007D9C]"
                : "text-[#525252] hover:text-[#007D9C] border-transparent"
            }`}
          >
            {item.label}
          </button>
        ))}
      </nav>

      {/* 3. Unified Full-Width White Surface: Details + Specs + Reviews + Reserved Space for Sliding Sticky Buy Box */}
      <div className="bg-white rounded-[10px] border border-[#ECECEC] overflow-x-clip">
        <div className="grid grid-cols-1 lg:grid-cols-12 items-start">
          {/* Left Content Column (8 cols) on unified white background */}
          <div className="lg:col-span-8 min-w-0 divide-y divide-[#F0F0F0]">
            {/* Product Details */}
            <section id="product-overview" className="p-5 sm:p-6 space-y-5">
              <div className="border-b border-[#F0F0F0] pb-3">
                <h2 className="text-lg font-bold text-[#262626] font-heading">
                  Product Details of {product.name}
                </h2>
              </div>

              <div className="space-y-3">
                <div
                  className={`text-sm text-[#525252] leading-relaxed whitespace-pre-line font-body ${
                    isLongDescription && !isDescExpanded ? "line-clamp-6" : ""
                  }`}
                >
                  {descriptionText}
                </div>

                {isLongDescription && (
                  <button
                    type="button"
                    onClick={() => setIsDescExpanded((prev) => !prev)}
                    className="px-4 py-1.5 rounded-[6px] border border-[#007D9C] text-[#007D9C] hover:bg-[#E6F7FB] text-xs font-semibold transition-colors cursor-pointer font-heading"
                  >
                    {isDescExpanded ? "Show Less" : "View More"}
                  </button>
                )}
              </div>

              {activeVariant?.attributes &&
                Object.keys(activeVariant.attributes).length > 0 && (
                  <div className="space-y-2 pt-4 border-t border-[#F0F0F0]">
                    <h3 className="text-xs font-bold text-[#262626] uppercase font-heading">
                      Selected Variant Features
                    </h3>
                    <div className="flex flex-wrap gap-2 text-xs">
                      {Object.entries(activeVariant.attributes).map(
                        ([key, val]) => (
                          <span
                            key={key}
                            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[4px] bg-[#E6F7FB] text-[#007D9C] font-medium"
                          >
                            <span className="text-[#525252] font-normal">
                              {key}:
                            </span>
                            {val}
                          </span>
                        ),
                      )}
                    </div>
                  </div>
                )}

              <div className="space-y-2.5 pt-4 border-t border-[#F0F0F0]">
                <h3 className="text-xs font-bold text-[#262626] uppercase font-heading">
                  Highlights &amp; Quality Standard
                </h3>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 text-xs text-[#525252]">
                  <div className="flex items-center gap-2">
                    <CheckCircle2 className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>Premium materials with high structural rigidity</span>
                  </div>
                  <div className="flex items-center gap-2">
                    <CheckCircle2 className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>Engineered for long-lasting performance</span>
                  </div>
                  <div className="flex items-center gap-2">
                    <CheckCircle2 className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>
                      Backed by official GOshop 100% genuine guarantee
                    </span>
                  </div>
                  <div className="flex items-center gap-2">
                    <CheckCircle2 className="w-4 h-4 text-[#007D9C] shrink-0" />
                    <span>Secure, tamper-evident protective packaging</span>
                  </div>
                </div>
              </div>
            </section>

            {/* Technical Specifications (2-column key-value list) */}
            <section id="product-specs" className="p-5 sm:p-6 space-y-4">
              <div className="border-b border-[#F0F0F0] pb-3">
                <h2 className="text-lg font-bold text-[#262626] font-heading">
                  Specifications
                </h2>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-x-8 gap-y-2.5 text-xs">
                <div className="flex justify-between gap-4 py-1.5 border-b border-[#F5F5F5]">
                  <span className="text-[#737373]">SKU</span>
                  <span className="font-mono font-medium text-[#262626] text-right">
                    {activeVariant?.sku || product.sku || "N/A"}
                  </span>
                </div>
                <div className="flex justify-between gap-4 py-1.5 border-b border-[#F5F5F5]">
                  <span className="text-[#737373]">Category</span>
                  <span className="font-medium text-[#007D9C] text-right">
                    {product.category_name || "General Catalog"}
                  </span>
                </div>
                <div className="flex justify-between gap-4 py-1.5 border-b border-[#F5F5F5]">
                  <span className="text-[#737373]">Availability</span>
                  <span
                    className={`font-semibold text-right ${
                      isInStock ? "text-[#007D9C]" : "text-rose-600"
                    }`}
                  >
                    {isInStock
                      ? `In Stock (${currentStock} units)`
                      : "Out of Stock"}
                  </span>
                </div>
                <div className="flex justify-between gap-4 py-1.5 border-b border-[#F5F5F5]">
                  <span className="text-[#737373]">Warranty</span>
                  <span className="font-medium text-[#262626] text-right">
                    Official Manufacturer Warranty
                  </span>
                </div>

                {mergedSpecs.map((spec) => (
                  <div
                    key={spec.key}
                    className="flex justify-between gap-4 py-1.5 border-b border-[#F5F5F5]"
                  >
                    <span className="text-[#737373] flex items-center gap-1.5">
                      {spec.key}
                      {spec.isVariant && (
                        <span className="text-[10px] bg-[#E6F7FB] text-[#007D9C] px-1.5 py-0.5 rounded-[4px] font-semibold">
                          Variant
                        </span>
                      )}
                    </span>
                    <span className="font-medium text-[#262626] text-right">
                      {spec.value}
                    </span>
                  </div>
                ))}
              </div>
            </section>

            {/* Customer Reviews Section (embedded seamlessly on unified white surface) */}
            <ProductReviewsSection
              productUuid={product.uuid}
              productName={product.name}
              productImageUrl={activeImage}
              initialSummary={initialSummary}
              initialReviews={initialReviews}
              embedded
            />
          </div>

          {/* Right Reserved Space (4 cols): Sticky Mini Buy Box slides in from right once main Buy Box scrolls out */}
          <aside
            aria-hidden={!showStickyBuyBox}
            className="hidden lg:block lg:col-span-4 sticky top-[172px] p-5 overflow-hidden"
          >
            <div
              className={`bg-white rounded-md border border-[#E5E5E5] shadow-[0_8px_24px_rgba(15,23,42,0.08)] p-4 space-y-3.5 transition-[translate,transform,opacity] duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] will-change-[translate,opacity] ${
                showStickyBuyBox
                  ? "translate-x-0 opacity-100 pointer-events-auto"
                  : "translate-x-[120%] opacity-0 pointer-events-none"
              }`}
            >
              <div className="flex items-start gap-3">
                {activeImage && (
                  <img
                    src={activeImage}
                    alt={product.name}
                    className="w-16 h-16 rounded-[6px] object-contain border border-[#ECECEC] bg-[#FAFAFA] shrink-0 p-1"
                  />
                )}
                <div className="min-w-0 space-y-1">
                  <p className="text-xs font-medium text-[#262626] line-clamp-2 leading-snug font-heading">
                    {product.name}
                  </p>
                  <p className="text-lg font-bold text-[#F26522] font-heading">
                    {formatCurrency(currentPrice)}
                  </p>
                  {activeVariant && (
                    <p className="text-sm text-[#737373] truncate">
                      Option: {activeVariantLabel}
                    </p>
                  )}
                </div>
              </div>

              {product.variants && product.variants.length > 0 && (
                <div className="pt-2 border-t border-[#F0F0F0] space-y-1.5">
                  <span className="text-sm font-semibold text-[#737373]">
                    Quick Option
                  </span>
                  <div className="flex flex-wrap gap-1.5 max-h-28 overflow-y-auto pr-1">
                    {product.variants.map((variant) => {
                      const isSelected = variant.uuid === selectedVariantUuid;
                      const isVariantAvailable =
                        (variant.stock_quantity ?? product.stock) > 0;
                      const variantTitle =
                        variant.title ||
                        variant.size ||
                        variant.color ||
                        variant.sku ||
                        "Variant";
                      return (
                        <button
                          key={variant.uuid}
                          type="button"
                          disabled={!isVariantAvailable}
                          tabIndex={showStickyBuyBox ? 0 : -1}
                          onClick={() =>
                            setSelectedVariantUuid(
                              isSelected ? undefined : variant.uuid,
                            )
                          }
                          className={`px-2 py-1 rounded-[4px] border text-sm font-medium truncate max-w-full transition-colors ${
                            isSelected
                              ? "border-[#007D9C] bg-[#E6F7FB] text-[#007D9C] font-semibold cursor-pointer"
                              : isVariantAvailable
                                ? "border-[#E5E5E5] hover:border-[#007D9C]/50 text-[#262626] cursor-pointer"
                                : "border-[#ECECEC] text-[#A3A3A3] opacity-60 cursor-not-allowed"
                          }`}
                        >
                          {variantTitle}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              <div className="grid grid-cols-2 gap-2 pt-2 border-t border-[#F0F0F0]">
                <button
                  type="button"
                  onClick={handleBuyNow}
                  disabled={!isInStock}
                  tabIndex={showStickyBuyBox ? 0 : -1}
                  className={`h-10 rounded-[6px] text-xs font-semibold font-heading transition-colors ${
                    isInStock
                      ? "border border-[#007D9C] text-[#007D9C] hover:bg-[#E6F7FB] cursor-pointer"
                      : "border border-[#E5E5E5] bg-[#F5F5F5] text-[#A3A3A3] cursor-not-allowed"
                  }`}
                >
                  Buy Now
                </button>
                <button
                  type="button"
                  onClick={handleAddToCart}
                  disabled={!isInStock}
                  tabIndex={showStickyBuyBox ? 0 : -1}
                  className={`h-10 rounded-[6px] text-xs font-semibold font-heading transition-colors ${
                    isInStock
                      ? "bg-[#F26522] hover:bg-[#D94E0F] text-white cursor-pointer"
                      : "bg-[#E5E5E5] text-[#A3A3A3] cursor-not-allowed"
                  }`}
                >
                  Add to Cart
                </button>
              </div>
            </div>
          </aside>
        </div>
      </div>

      {/* Image Zoom Lightbox */}
      {isLightboxOpen && activeImage && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Expanded product image"
          className="fixed inset-0 z-50 flex items-center justify-center p-4"
        >
          <div
            aria-hidden="true"
            onClick={() => setIsLightboxOpen(false)}
            className="fixed inset-0 bg-black/75"
          />
          <div className="relative z-10 max-w-3xl max-h-[85vh] bg-white rounded-lg p-2">
            <img
              src={activeImage}
              alt={product.name}
              className="max-w-full max-h-[80vh] object-contain rounded"
            />
            <button
              type="button"
              aria-label="Close image zoom"
              onClick={() => setIsLightboxOpen(false)}
              className="absolute top-3 right-3 w-8 h-8 rounded-full bg-black/65 text-white flex items-center justify-center hover:bg-black/85 transition-colors cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
