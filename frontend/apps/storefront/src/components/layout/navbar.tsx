"use client";

import React, { useState, useEffect, useRef } from "react";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCartStore } from "@/stores/cart-store";
import { useAuthStore } from "@/stores/auth-store";
import {
  ShoppingCart,
  User,
  Menu,
  X,
  HelpCircle,
  Clipboard,
  Package,
  LogOut,
  ChevronDown,
  ChevronRight,
  RotateCcw,
  Gamepad2,
  Cable,
  Headphones,
  Headset,
  Camera,
  MonitorSmartphone,
  House,
  Laptop,
  Watch,
  FlameIcon,
} from "lucide-react";
import { useMounted } from "@/hooks/use-mounted";
import { NotificationPopover } from "@/components/layout/notification-popover";
import { SearchAutocomplete } from "@/components/layout/search-autocomplete";
import { Button } from "@/components/ui/button";
import { authFetch } from "@/lib/api";
import { blockDeviceIntent } from "@/lib/device-intent";
import { useQueryClient } from "@tanstack/react-query";
import { resetChatSession } from "@/hooks/use-chat";
import { getImageUrl } from "@/lib/utils";

export function Navbar({ recentSearches = [] }: { recentSearches?: string[] }) {
  const router = useRouter();
  const { getTotalItems, openDrawer } = useCartStore();
  const { user, accessToken, reset, setUser } = useAuthStore();
  const queryClient = useQueryClient();

  const mounted = useMounted();
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [megaMenuOpen, setMegaMenuOpen] = useState(false);
  const [activeCategoryIdx, setActiveCategoryIdx] = useState(0);
  const [userDropdownOpen, setUserDropdownOpen] = useState(false);
  const [isScrolled, setIsScrolled] = useState(false);
  const [failedAvatarUrl, setFailedAvatarUrl] = useState<string | null>(null);
  const userMenuRef = useRef<HTMLDivElement>(null);
  const megaMenuRef = useRef<HTMLDivElement>(null);

  const isAuthenticated = Boolean(user && accessToken);
  const resolvedAvatarUrl = user?.avatarUrl ? getImageUrl(user.avatarUrl) : "";
  const showAvatarImage = Boolean(
    resolvedAvatarUrl && failedAvatarUrl !== resolvedAvatarUrl,
  );
  const totalCartItems = mounted && isAuthenticated ? getTotalItems() : 0;

  // Detect window scroll to toggle compact sticky header style
  useEffect(() => {
    const handleScroll = () => {
      setIsScrolled(window.scrollY > 30);
    };

    handleScroll();
    window.addEventListener("scroll", handleScroll, { passive: true });
    return () => window.removeEventListener("scroll", handleScroll);
  }, []);

  // Close dropdown on outside click
  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (
        userMenuRef.current &&
        !userMenuRef.current.contains(e.target as Node)
      ) {
        setUserDropdownOpen(false);
      }
      if (
        megaMenuRef.current &&
        !megaMenuRef.current.contains(e.target as Node)
      ) {
        setMegaMenuOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setMegaMenuOpen(false);
        setUserDropdownOpen(false);
      }
    };
    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, []);

  // The persisted store can predate the avatar field (or an account may set one
  // on another tab, e.g. the Google picture at signup), so the display profile
  // is re-synced once per session instead of trusting stale localStorage.
  useEffect(() => {
    if (!accessToken) return;

    let cancelled = false;
    authFetch("/api/v1/users/me")
      .then((res) => (res.ok ? res.json() : null))
      .then((json) => {
        const profile = json?.data;
        if (cancelled || !profile) return;
        const current = useAuthStore.getState().user;
        const avatarUrl = profile.avatar_url || current?.avatarUrl || "";
        const fullName = profile.full_name || current?.fullName || "";
        const email = profile.email || current?.email || "";
        const uuid = profile.uuid || current?.uuid;
        if (
          !current ||
          avatarUrl !== (current.avatarUrl || "") ||
          fullName !== (current.fullName || "") ||
          email !== (current.email || "") ||
          uuid !== current.uuid
        ) {
          setUser({
            ...(current ?? { email }),
            uuid,
            email,
            fullName,
            avatarUrl,
          });
        }
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, [accessToken, setUser]);

  const handleCartClick = () => {
    if (!isAuthenticated) {
      router.push("/login?redirect=/cart");
      return;
    }
    openDrawer();
  };

  const handleLogout = async () => {
    try {
      // Refresh token is an HttpOnly cookie; logout reads it server-side.
      await authFetch("/api/v1/auth/logout", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({}),
      });
    } catch {
      // Ignore network errors on logout
    }
    // Keep the anon cookie — the history behind it is the visitor's and comes
    // back on the next sign-in — but stop ranking shelves from it.
    blockDeviceIntent();
    // The chat cache and the assistant transcript are account data held in the
    // browser; without this the next login on this device opens the previous
    // customer's messages in both tabs.
    resetChatSession(queryClient);
    reset();
    setUserDropdownOpen(false);
    router.push("/login");
  };

  interface NavCategoryItem {
    name: string;
    href: string;
    badge?: string;
    children?: { name: string; href: string }[];
  }

  const [apiCategories, setApiCategories] = useState<NavCategoryItem[]>([]);

  useEffect(() => {
    fetch(
      `${process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080"}/api/v1/categories/tree`,
    )
      .then((res) => (res.ok ? res.json() : null))
      .then((json) => {
        if (json?.data && Array.isArray(json.data)) {
          const cats = json.data.map(
            (
              c: {
                category_name?: string;
                name?: string;
                slug?: string;
                uuid?: string;
                children?: Array<{
                  category_name?: string;
                  name?: string;
                  slug?: string;
                  uuid?: string;
                }>;
              },
              idx: number,
            ) => ({
              name: c.category_name || c.name || `Category ${idx}`,
              href: `/products?category=${c.slug || c.uuid || idx}`,
              children: c.children?.map((sub) => ({
                name: sub.category_name || sub.name || "Subcategory",
                href: `/products?category=${sub.slug || sub.uuid}`,
              })),
            }),
          );
          setApiCategories(cats);
        }
      })
      .catch(() => {});
  }, []);

  const pickCategoryIcon = (name: string): React.ElementType => {
    const lower = name.toLowerCase();
    if (
      lower.includes("laptop") ||
      lower.includes("computer") ||
      lower.includes("pc")
    )
      return Laptop;
    if (
      lower.includes("phone") ||
      lower.includes("tablet") ||
      lower.includes("mobile")
    )
      return MonitorSmartphone;
    if (
      lower.includes("audio") ||
      lower.includes("sound") ||
      lower.includes("headphone")
    )
      return Headphones;
    if (
      lower.includes("game") ||
      lower.includes("console") ||
      lower.includes("gaming")
    )
      return Gamepad2;
    if (lower.includes("camera") || lower.includes("photo")) return Camera;
    if (lower.includes("watch") || lower.includes("wearable")) return Watch;
    if (lower.includes("home") || lower.includes("appliance")) return House;
    if (lower.includes("cable") || lower.includes("accessor")) return Cable;
    return Package;
  };

  const defaultNavCategories: {
    name: string;
    href: string;
    icon: React.ElementType;
    badge?: string;
    isHighlight?: boolean;
    children?: { name: string; href: string }[];
  }[] = [
    {
      name: "Smartphones & Tablets",
      href: "/products?category=smartphones-tablets",
      icon: MonitorSmartphone,
      isHighlight: false,
    },
    {
      name: "Laptops & Computers",
      href: "/products?category=laptops-computers",
      icon: Laptop,
      isHighlight: false,
    },
    {
      name: "Audio & Sound",
      href: "/products?category=audio-sound",
      icon: Headphones,
      isHighlight: false,
    },
    {
      name: "Gaming Consoles",
      href: "/products?category=gaming-consoles",
      icon: Gamepad2,
      isHighlight: false,
    },
  ];

  const dynamicCategories: {
    name: string;
    href: string;
    icon: React.ElementType;
    badge?: string;
    isHighlight?: boolean;
    children?: { name: string; href: string }[];
  }[] =
    apiCategories.length > 0
      ? apiCategories.map((cat) => ({
          ...cat,
          icon: pickCategoryIcon(cat.name),
          isHighlight: false,
        }))
      : defaultNavCategories;

  const navCategories = [...dynamicCategories];
  const safeActiveIdx = Math.min(
    activeCategoryIdx,
    Math.max(0, navCategories.length - 1),
  );
  const activeCategory = navCategories[safeActiveIdx];

  const quickNavLinks = [
    { label: "All Products", href: "/products", highlight: false },
    { label: "Flash Deals", href: "/#deals", highlight: true },
    {
      label: "Best Sellers",
      href: "/products?sort=sales_desc",
      highlight: false,
    },
    { label: "New Arrivals", href: "/products?sort=newest", highlight: false },
    { label: "About", href: "/about", highlight: false },
    { label: "Contact", href: "/contact", highlight: false },
  ];

  return (
    <header className="sticky top-0 left-0 right-0 z-40 w-full transition-all duration-200">
      {/* 1. Main Navigation Bar Tier (GoLang Blue) */}
      <div
        className={`w-full bg-[#007D9C] border-b border-[#00637C] shadow-md transition-all duration-200 ${
          isScrolled ? "py-2.5 shadow-lg" : "py-3"
        }`}
      >
        <div className="max-w-7xl mx-auto px-4 sm:px-6 flex items-center justify-between gap-4 lg:gap-8">
          {/* Brand Logo & Tag */}
          <div className="flex items-center gap-3 shrink-0">
            <Link
              href="/"
              className="flex items-center gap-2 rounded-xl shadow-xs"
            >
              <Image
                src="/navbar_logo.png"
                alt="GOshop — Official E-commerce Store for Tech Collectors and Developers"
                width={176}
                height={32}
                sizes="180px"
                priority
                className="h-5 sm:h-8 w-auto object-contain"
              />
            </Link>
          </div>

          {/* Center: Omnichannel Search Bar (Desktop) */}
          <div className="hidden md:flex flex-1 max-w-xl mx-auto">
            <SearchAutocomplete recentSearches={recentSearches} />
          </div>

          {/* Right Action Hub: Hotline, Orders, Notifications, Cart, Account */}
          <div className="flex items-center gap-1.5 sm:gap-2.5">
            {/* Support Hotline */}
            <a
              href="tel:19006868"
              className="flex items-center gap-2 px-2.5 py-2 rounded-full text-white hover:text-[#007D9C] hover:bg-[#E6F7FB] transition-colors cursor-pointer"
              aria-label="Call support hotline 1900-6868"
              title="Hotline: 1900-6868 (8:00–21:00)"
            >
              <Headset className="w-6 h-6 shrink-0" aria-hidden="true" />
              <span className="hidden xl:flex flex-col text-left leading-tight">
                <span className="text-sm font-medium opacity-90">
                  Hotline
                </span>
                <span className="text-xs font-bold font-heading tracking-tight">
                  1900-6868
                </span>
              </span>
            </a>

            {/* My Orders — visible to everyone */}
            <Link
              href="/account/orders"
              className="w-10 h-10 flex items-center justify-center rounded-full text-white hover:text-[#007D9C] hover:bg-[#E6F7FB] transition-colors cursor-pointer"
              aria-label="My orders"
              title="My Orders"
            >
              <Clipboard className="w-6 h-6" aria-hidden="true" />
            </Link>

            {/* Real-time Notifications */}
            {isAuthenticated && <NotificationPopover isTransparent={false} />}

            {/* Cart Trigger with Live Counter & Subtotal */}
            <button
              type="button"
              onClick={handleCartClick}
              className="w-10 h-10 flex items-center justify-center rounded-full text-white hover:text-[#007D9C] hover:bg-[#E6F7FB] transition-colors cursor-pointer"
              aria-label={`Shopping cart with ${totalCartItems} items`}
              title="Shopping Cart"
            >
              <div className="relative flex items-center justify-center">
                <ShoppingCart className="w-6 h-6" aria-hidden="true" />
                {totalCartItems > 0 && (
                  <span className="absolute -top-2.5 -right-2.5 min-w-[19px] h-[19px] px-1 bg-[#F26522] text-white text-[10px] font-black rounded-full flex items-center justify-center ring-2 ring-[#007D9C] shadow-xs">
                    {totalCartItems > 99 ? "99+" : totalCartItems}
                  </span>
                )}
              </div>
            </button>

            {/* Account / User Menu */}
            {isAuthenticated ? (
              <div ref={userMenuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setUserDropdownOpen(!userDropdownOpen)}
                  className="flex items-center gap-2 p-1 sm:px-2.5 sm:py-1 text-white hover:underline transition-colors cursor-pointer"
                  aria-label={`${user?.fullName || user?.email?.split("@")[0] || "User"} account menu`}
                >
                  <div className="w-8 h-8 rounded-full bg-[#BAEAFF] border border-[#5CD4FF] text-[#004D62] font-bold flex items-center justify-center text-xs shadow-xs overflow-hidden">
                    {showAvatarImage ? (
                      <img
                        src={resolvedAvatarUrl}
                        alt=""
                        referrerPolicy="no-referrer"
                        onError={() => setFailedAvatarUrl(resolvedAvatarUrl)}
                        className="w-full h-full object-cover"
                      />
                    ) : (
                      <>
                        {user?.fullName
                          ? user.fullName[0].toUpperCase()
                          : user?.email
                            ? user.email[0].toUpperCase()
                            : "U"}
                      </>
                    )}
                  </div>
                  <div className="hidden sm:flex flex-col text-left">
                    <span className="text-xs font-bold text-white max-w-[90px] truncate leading-tight font-heading">
                      {user?.fullName || user?.email?.split("@")[0]}
                    </span>
                  </div>
                  <ChevronDown className="w-4 h-4 text-[#BAEAFF] hidden sm:inline" />
                </button>

                {/* Dropdown Menu */}
                {userDropdownOpen && (
                  <div className="absolute right-0 top-full mt-2 w-56 bg-white rounded-md shadow-2xl border border-slate-200/90 py-2 z-50 animate-in fade-in slide-in-from-top-2 duration-150 text-slate-900">
                    <div className="px-4 py-2.5 border-b border-slate-100 flex items-center gap-2.5">
                      <div className="w-9 h-9 rounded-full bg-[#E6F7FB] border border-[#BAEAFF] text-[#007D9C] font-bold flex items-center justify-center text-xs shrink-0 overflow-hidden">
                        {showAvatarImage ? (
                          <img
                            src={resolvedAvatarUrl}
                            alt=""
                            referrerPolicy="no-referrer"
                            onError={() =>
                              setFailedAvatarUrl(resolvedAvatarUrl)
                            }
                            className="w-full h-full object-cover"
                          />
                        ) : (
                          <>
                            {user?.fullName
                              ? user.fullName[0].toUpperCase()
                              : user?.email
                                ? user.email[0].toUpperCase()
                                : "U"}
                          </>
                        )}
                      </div>
                      <div className="min-w-0">
                        <p className="text-xs font-bold text-slate-900 truncate font-heading">
                          {user?.fullName || "Valued Customer"}
                        </p>
                        <p className="text-sm text-slate-400 truncate font-body">
                          {user?.email}
                        </p>
                      </div>
                    </div>

                    <div className="py-1">
                      <Link
                        href="/account"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <User className="w-4 h-4" />
                        <span>My Account Profile</span>
                      </Link>
                      <Link
                        href="/account/orders"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <Clipboard className="w-4 h-4" />
                        <span>My Orders</span>
                      </Link>
                      <Link
                        href="/account/returns"
                        onClick={() => setUserDropdownOpen(false)}
                        className="flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-[#E6F7FB] hover:text-[#007D9C] transition-colors"
                      >
                        <RotateCcw className="w-4 h-4" />
                        <span>Return Requests</span>
                      </Link>
                    </div>

                    <div className="pt-1 border-t border-slate-100">
                      <button
                        type="button"
                        onClick={handleLogout}
                        className="w-full flex items-center gap-2.5 px-4 py-2 text-xs font-semibold text-red-600 hover:bg-red-50 transition-colors text-left cursor-pointer"
                      >
                        <LogOut className="w-4 h-4" />
                        <span>Sign Out</span>
                      </button>
                    </div>
                  </div>
                )}
              </div>
            ) : (
              <div className="flex items-center gap-2">
                <Button
                  asChild
                  variant="secondary"
                  size="sm"
                  className="rounded-full bg-white text-[#007D9C] hover:bg-[#E6F7FB] font-bold px-4 border-0 shadow-xs"
                >
                  <Link href="/login">
                    <User className="w-4 h-4 text-[#007D9C]" />
                    <span>Sign In</span>
                  </Link>
                </Button>
                <Button
                  asChild
                  variant="outline"
                  size="sm"
                  className="hidden sm:inline-flex rounded-full bg-transparent text-white border-white/40 hover:bg-white/10 hover:text-white"
                >
                  <Link href="/register">Register</Link>
                </Button>
              </div>
            )}

            {/* Mobile Hamburger Toggle */}
            <button
              type="button"
              onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
              className="md:hidden w-10 h-10 rounded-xl flex items-center justify-center text-white hover:bg-white/15 transition-colors cursor-pointer"
              aria-label="Open mobile navigation"
            >
              {mobileMenuOpen ? (
                <X className="w-6 h-6" />
              ) : (
                <Menu className="w-6 h-6" />
              )}
            </button>
          </div>
        </div>
      </div>

      {/* 3. Secondary White Navigation Bar + GearVN-Style 2-Pane Category Mega-Menu */}
      <div
        ref={megaMenuRef}
        className="hidden md:block bg-white border-b border-[#E5E5E5] relative"
      >
        <div className="max-w-7xl mx-auto px-4 sm:px-6 relative">
          <nav
            aria-label="Primary categories and shortcuts"
            className="flex items-center gap-4 h-11"
          >
            {/* Single Categories Trigger Button */}
            <button
              type="button"
              onClick={() => {
                setMegaMenuOpen((open) => !open);
                setActiveCategoryIdx(0);
              }}
              aria-expanded={megaMenuOpen}
              aria-controls="navbar-category-megamenu"
              className="inline-flex items-center gap-2 px-3.5 py-1.5 text-sm text-black font-semibold transition-colors font-heading shrink-0 cursor-pointer"
            >
              {megaMenuOpen ? (
                <X className="w-5 h-5" aria-hidden="true" />
              ) : (
                <Menu className="w-5 h-5" aria-hidden="true" />
              )}
              <span>Categories</span>
              <ChevronDown
                className={`w-4 h-4 transition-transform duration-150 ${
                  megaMenuOpen ? "rotate-180" : ""
                }`}
                aria-hidden="true"
              />
            </button>

            <span
              className="h-4 w-px bg-[#94A3B8] shrink-0"
              aria-hidden="true"
            />

            {/* Clean Single-Row Quick Navigation Links */}
            <div className="flex items-center gap-1 lg:gap-2 overflow-x-auto custom-scrollbar">
              {quickNavLinks.map((item) => (
                <Link
                  key={item.href}
                  href={item.href}
                  onClick={() => setMegaMenuOpen(false)}
                  className={`inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-[6px] text-sm font-medium whitespace-nowrap transition-colors font-heading shrink-0 ${
                    item.highlight
                      ? "text-[#C2410C] hover:bg-[#FFF0E8] font-semibold"
                      : "text-[#262626] hover:text-[#007D9C] hover:bg-[#F5F5F5]"
                  }`}
                >
                  {item.highlight && (
                    <FlameIcon
                      className="w-4 h-4 fill-[#F26522] text-[#F26522]"
                      aria-hidden="true"
                    />
                  )}
                  <span>{item.label}</span>
                </Link>
              ))}
            </div>
          </nav>

          {/* Floating 2-Pane Category Mega-Menu */}
          {megaMenuOpen && (
            <>
              <div
                aria-hidden="true"
                onClick={() => setMegaMenuOpen(false)}
                className="fixed inset-x-0 bottom-0 top-[116px] bg-black/35 z-40"
              />
              <div
                id="navbar-category-megamenu"
                className="absolute left-4 right-4 sm:left-6 sm:right-6 top-full z-50 bg-white rounded-b-[10px] border border-t-0 border-[#E5E5E5] shadow-[0_18px_40px_rgba(15,23,42,0.16)] flex min-h-[340px] max-h-[70vh] overflow-hidden"
              >
                {/* Left Pane: All Root Categories */}
                <ul
                  aria-label="Product categories"
                  className="w-[260px] shrink-0 border-r border-[#ECECEC] bg-[#FAFAFA] overflow-y-auto py-2"
                >
                  {navCategories.map((cat, idx) => {
                    const Icon = cat.icon;
                    const isActive = idx === safeActiveIdx;
                    return (
                      <li key={`${cat.href}-${cat.name}-${idx}`}>
                        <Link
                          href={cat.href}
                          onMouseEnter={() => setActiveCategoryIdx(idx)}
                          onFocus={() => setActiveCategoryIdx(idx)}
                          onClick={() => setMegaMenuOpen(false)}
                          className={`flex items-center justify-between gap-2.5 px-3.5 py-2.5 text-sm transition-colors border-l-2 ${
                            isActive
                              ? "bg-white text-[#007D9C] font-semibold border-[#007D9C]"
                              : "border-transparent text-[#262626] font-medium hover:bg-white hover:text-[#007D9C]"
                          }`}
                        >
                          <span className="flex items-center gap-2.5 min-w-0">
                            <span
                              className={`w-7 h-7 rounded-[6px] flex items-center justify-center shrink-0 transition-colors ${
                                isActive
                                  ? "bg-[#E6F7FB] text-[#007D9C]"
                                  : "bg-[#F0F0F0] text-[#525252]"
                              }`}
                            >
                              <Icon className="w-4 h-4" aria-hidden="true" />
                            </span>
                            <span className="truncate font-heading">
                              {cat.name}
                            </span>
                          </span>
                          <ChevronRight
                            className={`w-4 h-4 shrink-0 ${
                              isActive ? "text-[#007D9C]" : "text-[#A3A3A3]"
                            }`}
                            aria-hidden="true"
                          />
                        </Link>
                      </li>
                    );
                  })}
                </ul>

                {/* Right Pane: Subcategory Flyout Grid */}
                <div className="flex-1 bg-white p-5 overflow-y-auto flex flex-col justify-between">
                  {activeCategory ? (
                    <div>
                      <div className="flex items-center justify-between gap-4 pb-3 mb-4 border-b border-[#ECECEC]">
                        <div className="flex items-center gap-2.5 min-w-0">
                          <span className="w-8 h-8 rounded-[6px] bg-[#E6F7FB] text-[#007D9C] flex items-center justify-center shrink-0">
                            <activeCategory.icon
                              className="w-4 h-4"
                              aria-hidden="true"
                            />
                          </span>
                          <h3 className="text-base font-bold text-[#262626] truncate font-heading">
                            {activeCategory.name}
                          </h3>
                        </div>
                        <Link
                          href={activeCategory.href}
                          onClick={() => setMegaMenuOpen(false)}
                          className="inline-flex items-center gap-0.5 text-sm font-semibold text-[#007D9C] hover:text-[#00637C] shrink-0 font-heading transition-colors"
                        >
                          <span>View all</span>
                          <ChevronRight
                            className="w-4 h-4"
                            aria-hidden="true"
                          />
                        </Link>
                      </div>

                      {activeCategory.children &&
                      activeCategory.children.length > 0 ? (
                        <div className="grid grid-cols-2 lg:grid-cols-3 gap-2.5">
                          {activeCategory.children.map((sub) => (
                            <Link
                              key={sub.href}
                              href={sub.href}
                              onClick={() => setMegaMenuOpen(false)}
                              className="flex items-center justify-between gap-2 px-3.5 py-2.5 rounded-lg bg-[#F5F5F5] hover:bg-[#E6F7FB] text-sm font-medium text-[#262626] hover:text-[#007D9C] transition-colors font-body"
                            >
                              <span className="truncate">{sub.name}</span>
                              <ChevronRight
                                className="w-3.5 h-3.5 shrink-0 opacity-60"
                                aria-hidden="true"
                              />
                            </Link>
                          ))}
                        </div>
                      ) : (
                        <div className="rounded-lg bg-[#FAFAFA] border border-[#ECECEC] p-6 flex flex-col items-start gap-3">
                          <p className="text-sm text-[#525252] font-body">
                            Explore all products in{" "}
                            <span className="font-semibold text-[#262626]">
                              {activeCategory.name}
                            </span>
                            .
                          </p>
                          <Link
                            href={activeCategory.href}
                            onClick={() => setMegaMenuOpen(false)}
                            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-[6px] bg-[#007D9C] hover:bg-[#00637C] text-white text-sm font-semibold transition-colors font-heading"
                          >
                            <span>Shop {activeCategory.name}</span>
                            <ChevronRight
                              className="w-4 h-4"
                              aria-hidden="true"
                            />
                          </Link>
                        </div>
                      )}
                    </div>
                  ) : null}

                  <div className="pt-4 mt-4 border-t border-[#F0F0F0] flex items-center justify-between text-xs text-[#737373]">
                    <span>Showing all {navCategories.length} categories</span>
                    <Link
                      href="/products"
                      onClick={() => setMegaMenuOpen(false)}
                      className="font-semibold text-[#007D9C] hover:underline"
                    >
                      Browse full catalog
                    </Link>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* 4. Mobile Navigation Drawer */}
      {mobileMenuOpen && (
        <div className="md:hidden fixed inset-x-0 top-[110px] bottom-0 bg-slate-950/60 backdrop-blur-xs z-50 animate-in fade-in-0">
          <div className="bg-white h-full max-h-[85vh] overflow-y-auto p-5 space-y-4 shadow-2xl border-t border-slate-200">
            {/* Mobile Search */}
            <SearchAutocomplete
              isMobile
              recentSearches={recentSearches}
              onClose={() => setMobileMenuOpen(false)}
            />

            {/* Category Navigation */}
            <div>
              <p className="text-sm font-bold text-slate-400 uppercase tracking-wider mb-2 font-heading">
                Shop Collections
              </p>
              <div className="space-y-2">
                {navCategories.map((cat, idx) => {
                  const Icon = cat.icon;
                  return (
                    <div
                      key={`mobile-${cat.href}-${cat.name}-${idx}`}
                      className="space-y-1"
                    >
                      <Link
                        href={cat.href}
                        onClick={() => setMobileMenuOpen(false)}
                        className="p-2.5 rounded-xl bg-slate-50 hover:bg-[#E6F7FB] border border-slate-200/80 flex items-center justify-between text-xs font-bold text-slate-800"
                      >
                        <div className="flex items-center gap-2.5 truncate">
                          <Icon className="w-4 h-4 text-[#00ADD8] shrink-0" />
                          <span className="truncate">{cat.name}</span>
                        </div>
                        {cat.badge && (
                          <span className="text-[9px] font-bold bg-[#BAEAFF] text-[#004D62] px-2 py-0.5 rounded-full shrink-0">
                            {cat.badge}
                          </span>
                        )}
                      </Link>
                      {cat.children && cat.children.length > 0 && (
                        <div className="pl-4 pr-1 py-1 space-y-1">
                          {cat.children.map((sub) => (
                            <Link
                              key={`mobile-sub-${sub.href}`}
                              href={sub.href}
                              onClick={() => setMobileMenuOpen(false)}
                              className="flex items-center justify-between p-2 rounded-lg bg-white border border-slate-100 text-xs font-medium text-slate-600 hover:text-[#007D9C]"
                            >
                              <span>{sub.name}</span>
                              <span className="text-[10px] text-slate-400">
                                ↳
                              </span>
                            </Link>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* Quick Links */}
            <div className="pt-2 border-t border-slate-100 space-y-1">
              <Link
                href="/account/orders"
                onClick={() => setMobileMenuOpen(false)}
                className="flex items-center justify-between p-2.5 rounded-xl hover:bg-slate-50 text-xs font-semibold text-slate-700"
              >
                <span className="flex items-center gap-2">
                  <Package className="w-4 h-4 text-slate-400" />
                  <span>Track My Order</span>
                </span>
                <span className="text-slate-400 text-[10px]">GHN Express</span>
              </Link>
              <Link
                href="/faq"
                onClick={() => setMobileMenuOpen(false)}
                className="flex items-center justify-between p-2.5 rounded-xl hover:bg-slate-50 text-xs font-semibold text-slate-700"
              >
                <span className="flex items-center gap-2">
                  <HelpCircle className="w-4 h-4 text-slate-400" />
                  <span>Help Center & FAQ</span>
                </span>
              </Link>
            </div>

            {/* Mobile Auth Action */}
            {!isAuthenticated && (
              <div className="pt-2 border-t border-slate-100 grid grid-cols-2 gap-2">
                <Button
                  asChild
                  variant="default"
                  size="default"
                  onClick={() => setMobileMenuOpen(false)}
                >
                  <Link href="/login">Sign In</Link>
                </Button>
                <Button
                  asChild
                  variant="secondary"
                  size="default"
                  onClick={() => setMobileMenuOpen(false)}
                >
                  <Link href="/register">Create Account</Link>
                </Button>
              </div>
            )}
          </div>
        </div>
      )}
    </header>
  );
}
