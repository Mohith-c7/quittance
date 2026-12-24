import { useMutation, useQueryClient } from "@tanstack/react-query";

import { signOut } from "../api/client";
import { endSession } from "./session";

export function useSignOut() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: signOut,
    onSuccess: () => endSession(client),
  });
}
