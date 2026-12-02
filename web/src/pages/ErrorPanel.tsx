import { AlertTriangle } from "lucide-react";
import { ApiError } from "../lib/api";

export function ErrorPanel({ error }: { error: unknown }) {
  const message = error instanceof Error ? error.message : String(error);
  const offline = error instanceof ApiError && error.status === 0;
  return (
    <div className="flex gap-3 rounded-xl border border-red-200 bg-red-50 p-4 text-sm">
      <AlertTriangle className="mt-0.5 size-5 shrink-0 text-red-600" />
      <div>
        <p className="font-medium text-red-800">{offline ? "Ward is unreachable" : "Something went wrong"}</p>
        <p className="mt-1 text-red-700">{message}</p>
      </div>
    </div>
  );
}
