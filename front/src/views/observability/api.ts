import { useApi } from "@/composables/useApi";
import type {
  MyObservabilityAuditEvent,
  MyObservabilityInteractionsResponse,
  MyObservabilityOverview,
  MyObservabilityPage,
} from "@/types";

export function fetchMyObservabilityOverview() {
  const { get } = useApi();
  return get<MyObservabilityOverview>("/api/my/observability/overview");
}

export function fetchMyObservabilityInteractions(options: {
  page?: number;
  limit?: number;
  includeDeliveries?: boolean;
} = {}) {
  const { get } = useApi();
  const params: Record<string, unknown> = {
    page: options.page ?? 1,
    limit: options.limit ?? 20,
  };
  if (options.includeDeliveries) params.include = "deliveries";
  return get<MyObservabilityInteractionsResponse>(
    "/api/my/observability/interactions",
    params,
  );
}

export function fetchMyObservabilityAudit(options: {
  page?: number;
  limit?: number;
} = {}) {
  const { get } = useApi();
  return get<MyObservabilityPage<MyObservabilityAuditEvent>>(
    "/api/my/observability/audit",
    { page: options.page ?? 1, limit: options.limit ?? 20 },
  );
}
