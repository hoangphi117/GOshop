"use client";

import React, { useState, useEffect, useCallback } from "react";
import { useAuthStore } from "@/stores/auth-store";
import { GoLoader } from "@/components/ui/go-loader";
import { authFetch, API_BASE_URL, API_KEY } from "@/lib/api";
import { extractErrorMessage } from "@/lib/utils";
import {
  MapPin,
  Plus,
  Pencil,
  Trash2,
  CheckCircle2,
  Home,
  Building2,
  Loader2,
  X,
  ShieldCheck,
} from "lucide-react";
import { toast } from "sonner";

interface Province {
  province_id: number;
  province_name: string;
  code: string;
}

interface District {
  district_id: number;
  province_id: number;
  district_name: string;
  code: string;
}

interface Ward {
  ward_code: string;
  district_id: number;
  ward_name: string;
}

interface UserAddress {
  uuid: string;
  label: string;
  name: string;
  phone: string;
  address: string;
  province_id?: number;
  province_name?: string;
  district_id?: number;
  district_name?: string;
  ward_code?: string;
  ward_name?: string;
  full_address: string;
  is_default?: boolean;
}

export default function AddressesPage() {
  const { accessToken, user } = useAuthStore();
  const [addresses, setAddresses] = useState<UserAddress[]>([]);
  const [loading, setLoading] = useState(true);
  const [showAddForm, setShowAddForm] = useState(false);
  const [editingUuid, setEditingUuid] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [deletingUuid, setDeletingUuid] = useState<string | null>(null);

  // Form State
  const [label, setLabel] = useState("Home");
  const [name, setName] = useState(user?.fullName || "");
  const [phone, setPhone] = useState("");
  const [address, setAddress] = useState("");
  const [isDefault, setIsDefault] = useState(false);

  // GHN Cascading Address State
  const [provinces, setProvinces] = useState<Province[]>([]);
  const [districts, setDistricts] = useState<District[]>([]);
  const [wards, setWards] = useState<Ward[]>([]);

  const [provinceId, setProvinceId] = useState<number | null>(null);
  const [provinceName, setProvinceName] = useState("");
  const [districtId, setDistrictId] = useState<number | null>(null);
  const [districtName, setDistrictName] = useState("");
  const [wardCode, setWardCode] = useState("");
  const [wardName, setWardName] = useState("");

  const [isLoadingProvinces, setIsLoadingProvinces] = useState(false);
  const [isLoadingDistricts, setIsLoadingDistricts] = useState(false);
  const [isLoadingWards, setIsLoadingWards] = useState(false);

  const fetchAddresses = useCallback(async () => {
    if (!accessToken) return;
    try {
      const res = await authFetch("/api/v1/addresses");
      if (res.ok) {
        const json = await res.json();
        if (json?.data && Array.isArray(json.data)) {
          setAddresses(json.data);
        } else {
          setAddresses([]);
        }
      }
    } catch {
      setAddresses([]);
    } finally {
      setLoading(false);
    }
  }, [accessToken]);

  useEffect(() => {
    fetchAddresses();
  }, [fetchAddresses]);

  // Load provinces on mount
  useEffect(() => {
    setIsLoadingProvinces(true);
    fetch(`${API_BASE_URL}/api/v1/shipping/provinces`, {
      headers: { "x-api-key": API_KEY },
    })
      .then((res) => (res.ok ? res.json() : null))
      .then((data) => {
        if (data?.data && Array.isArray(data.data)) {
          const sorted = [...data.data].sort((a: Province, b: Province) =>
            a.province_name.localeCompare(b.province_name),
          );
          setProvinces(sorted);
        }
      })
      .catch(() => {})
      .finally(() => setIsLoadingProvinces(false));
  }, []);

  const loadDistricts = async (
    pId: number,
    targetDistrictId?: number,
    targetWardCode?: string,
    targetWardName?: string,
  ) => {
    setIsLoadingDistricts(true);
    setDistricts([]);
    setWards([]);
    setDistrictId(null);
    setDistrictName("");
    setWardCode("");
    setWardName("");

    try {
      const res = await fetch(
        `${API_BASE_URL}/api/v1/shipping/districts?province_id=${pId}`,
        {
          headers: { "x-api-key": API_KEY },
        },
      );
      if (res.ok) {
        const json = await res.json();
        if (json?.data && Array.isArray(json.data)) {
          const sorted: District[] = [...json.data].sort(
            (a: District, b: District) =>
              a.district_name.localeCompare(b.district_name),
          );
          setDistricts(sorted);

          if (targetDistrictId) {
            const matched = sorted.find(
              (d) => d.district_id === targetDistrictId,
            );
            if (matched) {
              setDistrictId(matched.district_id);
              setDistrictName(matched.district_name);
              loadWards(matched.district_id, targetWardCode, targetWardName);
            }
          }
        }
      }
    } catch {
      toast.error("Failed to load districts.");
    } finally {
      setIsLoadingDistricts(false);
    }
  };

  const loadWards = async (
    dId: number,
    targetWardCode?: string,
    targetWardName?: string,
  ) => {
    setIsLoadingWards(true);
    setWards([]);
    setWardCode("");
    setWardName("");

    try {
      const res = await fetch(
        `${API_BASE_URL}/api/v1/shipping/wards?district_id=${dId}`,
        {
          headers: { "x-api-key": API_KEY },
        },
      );
      if (res.ok) {
        const json = await res.json();
        if (json?.data && Array.isArray(json.data)) {
          const sorted: Ward[] = [...json.data].sort((a: Ward, b: Ward) =>
            a.ward_name.localeCompare(b.ward_name),
          );
          setWards(sorted);

          if (targetWardCode) {
            const matched = sorted.find(
              (w) => String(w.ward_code) === String(targetWardCode),
            );
            if (matched) {
              setWardCode(matched.ward_code);
              setWardName(targetWardName || matched.ward_name);
            }
          }
        }
      }
    } catch {
      toast.error("Failed to load wards.");
    } finally {
      setIsLoadingWards(false);
    }
  };

  const resetForm = () => {
    setEditingUuid(null);
    setName(user?.fullName || "");
    setPhone("");
    setAddress("");
    setLabel("Home");
    setProvinceId(null);
    setProvinceName("");
    setDistrictId(null);
    setDistrictName("");
    setWardCode("");
    setWardName("");
    setDistricts([]);
    setWards([]);
    setIsDefault(false);
  };

  const openCreateForm = () => {
    resetForm();
    setShowAddForm(true);
  };

  const openEditForm = (addr: UserAddress) => {
    setEditingUuid(addr.uuid);
    setName(addr.name || "");
    setPhone(addr.phone || "");
    setAddress(addr.address || "");
    setLabel(addr.label || "Home");
    setIsDefault(Boolean(addr.is_default));
    setProvinceId(addr.province_id || null);
    setProvinceName(addr.province_name || "");
    setDistrictId(null);
    setDistrictName("");
    setWardCode("");
    setWardName("");
    setDistricts([]);
    setWards([]);
    setShowAddForm(true);

    if (addr.province_id) {
      loadDistricts(
        addr.province_id,
        addr.district_id,
        addr.ward_code,
        addr.ward_name,
      );
    }
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  const handleProvinceChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const id = Number(e.target.value);
    if (!id) {
      setProvinceId(null);
      setProvinceName("");
      setDistricts([]);
      setWards([]);
      setDistrictId(null);
      setDistrictName("");
      setWardCode("");
      setWardName("");
      return;
    }
    const found = provinces.find((p) => p.province_id === id);
    setProvinceId(id);
    setProvinceName(found?.province_name || "");
    loadDistricts(id);
  };

  const handleDistrictChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const id = Number(e.target.value);
    if (!id) {
      setDistrictId(null);
      setDistrictName("");
      setWards([]);
      setWardCode("");
      setWardName("");
      return;
    }
    const found = districts.find((d) => d.district_id === id);
    setDistrictId(id);
    setDistrictName(found?.district_name || "");
    loadWards(id);
  };

  const handleWardChange = (e: React.ChangeEvent<HTMLSelectElement>) => {
    const code = e.target.value;
    if (!code) {
      setWardCode("");
      setWardName("");
      return;
    }
    const found = wards.find((w) => String(w.ward_code) === String(code));
    setWardCode(code);
    setWardName(found?.ward_name || "");
  };

  const handleSubmitAddress = async (e: React.FormEvent) => {
    e.preventDefault();

    const trimmedName = name.trim();
    if (trimmedName.length < 2) {
      toast.error("Recipient Name must be at least 2 characters.");
      return;
    }

    const cleanPhone = phone.trim().replace(/[\s.-]+/g, "");
    if (cleanPhone.length < 9) {
      toast.error("Phone number must be at least 9 digits.");
      return;
    }

    const trimmedAddress = address.trim();
    if (trimmedAddress.length < 5) {
      toast.error("Street address must be at least 5 characters.");
      return;
    }

    const finalProvName =
      provinceName ||
      provinces.find((p) => p.province_id === provinceId)?.province_name ||
      "";
    if (!provinceId || !finalProvName) {
      toast.error("Please select a City / Province.");
      return;
    }

    const finalDistName =
      districtName ||
      districts.find((d) => d.district_id === districtId)?.district_name ||
      "";
    if (!districtId || !finalDistName) {
      toast.error("Please select a District.");
      return;
    }

    const finalWardName =
      wardName ||
      wards.find((w) => String(w.ward_code) === String(wardCode))?.ward_name ||
      "";
    if (!wardCode || !finalWardName) {
      toast.error("Please select a Ward.");
      return;
    }

    setSubmitting(true);

    const payload = {
      label: label || "Home",
      name: trimmedName,
      phone: cleanPhone,
      address: trimmedAddress,
      province_id: Number(provinceId),
      province_name: finalProvName,
      district_id: Number(districtId),
      district_name: finalDistName,
      ward_code: String(wardCode),
      ward_name: finalWardName,
      is_default: isDefault,
    };

    try {
      const url = editingUuid
        ? `/api/v1/addresses/${editingUuid}`
        : "/api/v1/addresses";
      const method = editingUuid ? "PUT" : "POST";

      const res = await authFetch(url, {
        method,
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify(payload),
      });

      if (!res.ok) {
        const errJson = await res.json().catch(() => null);
        throw new Error(
          extractErrorMessage(
            errJson,
            editingUuid
              ? "Failed to update address."
              : "Failed to create address.",
          ),
        );
      }

      toast.success(
        editingUuid
          ? "Address updated successfully!"
          : "Address saved successfully!",
      );
      setShowAddForm(false);
      resetForm();

      fetchAddresses();
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Error adding address";
      toast.error(msg);
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (uuid: string) => {
    if (!window.confirm("Are you sure you want to remove this address?"))
      return;

    setDeletingUuid(uuid);
    try {
      const res = await authFetch(`/api/v1/addresses/${uuid}`, {
        method: "DELETE",
      });

      if (!res.ok) {
        const errJson = await res.json().catch(() => null);
        throw new Error(
          extractErrorMessage(errJson, "Failed to delete address."),
        );
      }

      toast.success("Address removed.");
      setAddresses((prev) => prev.filter((a) => a.uuid !== uuid));
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : "Could not remove address.";
      toast.error(msg);
    } finally {
      setDeletingUuid(null);
    }
  };

  const handleSetDefault = async (uuid: string) => {
    try {
      const res = await authFetch(`/api/v1/addresses/${uuid}/default`, {
        method: "PATCH",
      });

      if (!res.ok) {
        const errJson = await res.json().catch(() => null);
        throw new Error(
          extractErrorMessage(errJson, "Failed to update default address."),
        );
      }

      toast.success("Default address updated.");
      fetchAddresses();
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : "Could not set default address.";
      toast.error(msg);
    }
  };

  if (loading) {
    return (
      <div
        className="p-8 rounded-md bg-white border border-[#E2E8F0] shadow-sm flex items-center justify-center min-h-[300px]"
        style={{ fontFamily: 'var(--font-body, "Nunito Sans", sans-serif)' }}
      >
        <GoLoader width={160} label="Loading addresses" />
      </div>
    );
  }

  return (
    <div
      className="space-y-6"
      style={{ fontFamily: 'var(--font-body, "Nunito Sans", sans-serif)' }}
    >
      {/* Top Header & Add Button */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-2 border-b border-[#E2E8F0]">
        <div>
          <h1
            className="text-2xl font-bold text-text-primary"
            style={{ fontFamily: 'var(--font-heading, "Rubik", sans-serif)' }}
          >
            Shipping Addresses
          </h1>
          <p className="text-sm text-text-secondary">
            Manage your delivery destinations and set your default shipping
            destination.
          </p>
        </div>

        <button
          type="button"
          onClick={() => {
            if (showAddForm) {
              setShowAddForm(false);
              resetForm();
            } else {
              openCreateForm();
            }
          }}
          className="inline-flex items-center justify-center gap-2 bg-[#007D9C] text-white px-4 py-2.5 rounded-md text-sm font-semibold hover:bg-[#00657E] transition-colors cursor-pointer"
        >
          {showAddForm ? (
            <X className="w-4 h-4" />
          ) : (
            <Plus className="w-4 h-4" />
          )}
          <span>{showAddForm ? "Close Form" : "Add New Address"}</span>
        </button>
      </div>

      {/* Add New Address Form Modal/Panel */}
      {showAddForm && (
        <div className="bg-white border border-[#E2E8F0] rounded-md p-6 md:p-8 space-y-6 shadow-sm animate-fade-in">
          <div className="flex items-center justify-between pb-4 border-b border-[#E2E8F0]">
            <div>
              <h2
                className="text-lg font-bold text-text-primary"
                style={{
                  fontFamily: 'var(--font-heading, "Rubik", sans-serif)',
                }}
              >
                {editingUuid
                  ? "Edit Delivery Address"
                  : "Add New Delivery Address"}
              </h2>
              <p className="text-xs text-text-secondary mt-1">
                All fields marked with an asterisk (
                <span className="text-rose-500">*</span>) are required for
                express courier delivery.
              </p>
            </div>
            <button
              type="button"
              onClick={() => {
                setShowAddForm(false);
                resetForm();
              }}
              className="w-8 h-8 rounded-full bg-[#E2E8F0]/50 text-text-secondary hover:text-text-primary hover:bg-[#E2E8F0] flex items-center justify-center transition-colors cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          <form onSubmit={handleSubmitAddress} className="space-y-5">
            {/* Full Name & Phone Row */}
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="space-y-1.5">
                <label
                  htmlFor="address-recipient-name"
                  className="block text-xs font-semibold text-text-primary"
                >
                  Full Recipient Name <span className="text-rose-500">*</span>
                </label>
                <input
                  id="address-recipient-name"
                  type="text"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="e.g. Alex Nguyen"
                  className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary placeholder-[#94A3B8] focus:border-primary focus:outline-none"
                />
              </div>
              <div className="space-y-1.5">
                <label
                  htmlFor="address-phone-number"
                  className="block text-xs font-semibold text-text-primary"
                >
                  Phone Number <span className="text-rose-500">*</span>
                </label>
                <div className="relative">
                  <input
                    id="address-phone-number"
                    type="tel"
                    required
                    value={phone}
                    onChange={(e) => setPhone(e.target.value)}
                    placeholder="e.g. +84 912 345 678"
                    className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary placeholder-[#94A3B8] focus:border-primary focus:outline-none"
                  />
                </div>
              </div>
            </div>

            {/* Address Label */}
            <div className="space-y-1.5">
              <label className="block text-xs font-semibold text-text-primary">
                Address Label
              </label>
              <div className="flex items-center gap-2">
                {["Home", "Office", "Other"].map((l) => (
                  <button
                    key={l}
                    type="button"
                    onClick={() => setLabel(l)}
                    className={`px-3 py-1.5 rounded-md text-xs font-bold border transition-all cursor-pointer ${
                      label === l
                        ? "border-[#007D9C] bg-[#E0F7FC] text-[#007D9C]"
                        : "border-[#CBD5E1] bg-white text-text-secondary hover:bg-[#F8FAFC]"
                    }`}
                  >
                    {l}
                  </button>
                ))}
              </div>
            </div>

            {/* Geographic Selectors: City, District, Ward */}
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <div className="space-y-1.5">
                <label className="block text-xs font-semibold text-text-primary">
                  Province / City <span className="text-rose-500">*</span>
                </label>
                <select
                  required
                  value={provinceId || ""}
                  onChange={handleProvinceChange}
                  disabled={isLoadingProvinces}
                  className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary bg-white focus:border-primary focus:outline-none cursor-pointer"
                >
                  <option value="">
                    {isLoadingProvinces
                      ? "Loading..."
                      : "-- Select Province --"}
                  </option>
                  {provinces.map((p) => (
                    <option key={p.province_id} value={p.province_id}>
                      {p.province_name}
                    </option>
                  ))}
                </select>
              </div>

              <div className="space-y-1.5">
                <label className="block text-xs font-semibold text-text-primary">
                  District <span className="text-rose-500">*</span>
                </label>
                <select
                  required
                  value={districtId || ""}
                  onChange={handleDistrictChange}
                  disabled={!provinceId || isLoadingDistricts}
                  className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary bg-white focus:border-primary focus:outline-none cursor-pointer"
                >
                  <option value="">
                    {isLoadingDistricts
                      ? "Loading..."
                      : !provinceId
                        ? "Select province first"
                        : "-- Select District --"}
                  </option>
                  {districts.map((d) => (
                    <option key={d.district_id} value={d.district_id}>
                      {d.district_name}
                    </option>
                  ))}
                </select>
              </div>

              <div className="space-y-1.5">
                <label className="block text-xs font-semibold text-text-primary">
                  Ward <span className="text-rose-500">*</span>
                </label>
                <select
                  required
                  value={wardCode || ""}
                  onChange={handleWardChange}
                  disabled={!districtId || isLoadingWards}
                  className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary bg-white focus:border-primary focus:outline-none cursor-pointer"
                >
                  <option value="">
                    {isLoadingWards
                      ? "Loading..."
                      : !districtId
                        ? "Select district first"
                        : "-- Select Ward --"}
                  </option>
                  {wards.map((w) => (
                    <option key={w.ward_code} value={w.ward_code}>
                      {w.ward_name}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {/* Detailed Street Address */}
            <div className="space-y-1.5">
              <label
                htmlFor="address-street-detail"
                className="block text-xs font-semibold text-text-primary"
              >
                Street Name & Building / Unit Number{" "}
                <span className="text-rose-500">*</span>
              </label>
              <input
                id="address-street-detail"
                type="text"
                required
                value={address}
                onChange={(e) => setAddress(e.target.value)}
                placeholder="e.g. 123 Le Loi Street, Floor 4, Suite 402"
                className="w-full border border-[#CBD5E1] rounded-md p-2.5 text-sm text-text-primary placeholder-[#94A3B8] focus:border-primary focus:outline-none"
              />
            </div>

            {/* Checkbox Default Choice */}
            <div className="pt-2">
              <label className="inline-flex items-center gap-2 cursor-pointer select-none">
                <input
                  type="checkbox"
                  checked={isDefault}
                  onChange={(e) => setIsDefault(e.target.checked)}
                  className="rounded-md border-[#CBD5E1] text-[#007D9C] focus:ring-0 h-4 w-4 cursor-pointer"
                />
                <span className="text-xs text-text-primary">
                  Set as default
                </span>
              </label>
            </div>

            {/* Action Buttons */}
            <div className="pt-4 flex items-center justify-end gap-3 border-t border-[#E2E8F0]">
              <button
                type="button"
                onClick={() => {
                  setShowAddForm(false);
                  resetForm();
                }}
                disabled={submitting}
                className="bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs font-bold px-5 py-2.5 rounded-md transition-colors cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="bg-[#007D9C] hover:bg-[#00657e] text-white text-xs font-bold px-6 py-2.5 rounded-md inline-flex items-center gap-2 transition-colors cursor-pointer disabled:opacity-50"
              >
                {submitting ? (
                  <>
                    <Loader2 className="w-4 h-4 animate-spin" />
                    <span>Saving...</span>
                  </>
                ) : (
                  <>
                    {editingUuid ? (
                      <Pencil className="w-4 h-4" />
                    ) : (
                      <Plus className="w-4 h-4" />
                    )}
                    <span>
                      {editingUuid ? "Update Address" : "Save Address"}
                    </span>
                  </>
                )}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Saved Addresses Cards List arranged in Horizontal Grid (2 columns on desktop) */}
      <div>
        <div className="flex items-center justify-between mb-4">
          <span className="font-bold text-xs text-text-primary uppercase tracking-wide">
            Saved Locations ({addresses.length})
          </span>
        </div>

        {addresses.length === 0 ? (
          <div className="p-12 text-center border border-dashed border-[#CBD5E1] rounded-md space-y-3 bg-white">
            <div className="w-14 h-14 rounded-md bg-[#E0F7FC] text-[#007D9C] flex items-center justify-center mx-auto">
              <MapPin className="w-7 h-7" />
            </div>
            <h3
              className="text-sm font-bold text-text-primary"
              style={{ fontFamily: 'var(--font-heading, "Rubik", sans-serif)' }}
            >
              No saved addresses
            </h3>
            <p className="text-xs text-text-secondary max-w-sm mx-auto">
              Add a shipping address to speed up your future checkout process.
            </p>
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {addresses.map((addr) => (
              <div
                key={addr.uuid}
                className={`p-5 rounded-md border flex flex-col justify-between relative transition-all ${
                  addr.is_default
                    ? "bg-white border-2 border-[#007D9C] shadow-2xs"
                    : "bg-white border-[#E2E8F0] hover:border-[#CBD5E1]"
                }`}
              >
                <div>
                  {/* Top Row with Names and Badges */}
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-center gap-2.5">
                      <div className="w-9 h-9 rounded-md bg-[#E0F7FC] text-[#007D9C] flex items-center justify-center shrink-0">
                        {addr.label === "Office" ? (
                          <Building2 className="w-5 h-5" />
                        ) : (
                          <Home className="w-5 h-5" />
                        )}
                      </div>
                      <div>
                        <h3
                          className="font-bold text-sm text-text-primary"
                          style={{
                            fontFamily:
                              'var(--font-heading, "Rubik", sans-serif)',
                          }}
                        >
                          {addr.name}
                        </h3>
                        <p className="text-xs text-text-secondary mt-0.5">
                          {addr.phone}
                        </p>
                      </div>
                    </div>

                    <div className="flex items-center gap-2 flex-wrap justify-end">
                      {addr.is_default && (
                        <span className="text-[#007D9C] text-sm font-bold">
                          DEFAULT
                        </span>
                      )}
                      <span className="text-slate-600 text-sm font-semibold">
                        {addr.label || "Home"}
                      </span>
                    </div>
                  </div>

                  {/* Address Body */}
                  <p className="text-xs text-[#334155] leading-relaxed mt-4 mb-5">
                    {addr.full_address || addr.address}
                  </p>
                </div>

                {/* Footer Actions */}
                <div className="pt-4 border-t border-[#E2E8F0] flex items-center justify-between text-xs">
                  {!addr.is_default ? (
                    <button
                      type="button"
                      onClick={() => handleSetDefault(addr.uuid)}
                      className="border border-[#007D9C] text-[#007D9C] hover:bg-[#E0F7FC] px-2.5 py-1.5 rounded-md font-semibold transition-colors cursor-pointer"
                    >
                      Set as Default
                    </button>
                  ) : (
                    <span className="inline-flex items-center gap-1.5 text-[#007D9C] font-semibold">
                      <CheckCircle2 className="w-4 h-4 text-[#007D9C]" />
                      <span>Default</span>
                    </span>
                  )}

                  <div className="flex items-center gap-3">
                    <button
                      type="button"
                      onClick={() => openEditForm(addr)}
                      className="text-[#007D9C] hover:underline font-semibold inline-flex items-center gap-1 cursor-pointer"
                    >
                      <Pencil className="w-3.5 h-3.5" />
                      <span>Edit</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => handleDelete(addr.uuid)}
                      disabled={deletingUuid === addr.uuid}
                      className="text-rose-600 hover:underline font-semibold inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>Delete</span>
                    </button>
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
