// Plan 98 outbound messages: SalesCompel's own Setup design, sourced from the
// plan's compatibility record.
const messages = "/services/data/v65.0/candidate/outboundMessages";
const deliveries = "/services/data/v65.0/candidate/outboundDeliveries";
export const outboundSource = "docs/compat/plan-98-outbound-messages.md";
export const outboundOperations = [
  [messages, "get", "candidateOutboundMessagesList", ["200"]],
  [messages + "/{id}", "get", "candidateOutboundMessagesGet", ["200"]],
  [messages + "/{id}", "patch", "candidateOutboundMessagesUpdate", ["200"]],
  [
    messages + "/{id}/wsdl",
    "get",
    "candidateOutboundMessagesWsdl",
    ["200", "409"],
  ],
  [deliveries, "get", "candidateOutboundDeliveriesList", ["200"]],
  [
    deliveries + "/{id}",
    "delete",
    "candidateOutboundDeliveriesDelete",
    ["204", "409"],
  ],
  [
    deliveries + "/{id}/retry",
    "post",
    "candidateOutboundDeliveriesRetry",
    ["200", "409"],
  ],
] as const;

export function candidateOutboundOperation(path: string, id: string) {
  return outboundOperations.some(
    ([p, , operation]) => p === path && operation === id,
  );
}
