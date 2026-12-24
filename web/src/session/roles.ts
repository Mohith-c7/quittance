import type { Role } from "../api/client";

export const roleLabels: Record<Role, string> = {
  admin: "Admin",
  approver: "Approver",
  analyst: "Analyst",
  viewer: "Viewer",
};

export const roleOptions = (["viewer", "analyst", "approver", "admin"] as const).map((value) => ({
  value,
  label: roleLabels[value],
}));
