import { Notice } from "@/components/caravan/ui";
import { ApiError } from "@/lib/api";

export function ErrorPanel({ error }: { error: unknown }) {
  const message = error instanceof Error ? error.message : String(error);
  const offline = error instanceof ApiError && error.status === 0;
  return (
    <Notice tone="error" title={offline ? "Caravan is unreachable" : "Something went wrong"}>
      {message}
    </Notice>
  );
}
