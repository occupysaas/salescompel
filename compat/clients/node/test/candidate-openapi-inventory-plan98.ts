// Plan 98 outbound messages: SalesCompel's own Setup design.
const source = "docs/compat/plan-98-outbound-messages.md";
const messages = "/services/data/v65.0/candidate/outboundMessages";
const deliveries = "/services/data/v65.0/candidate/outboundDeliveries";
export const plan98Sources: Record<string, string> = {
  [messages]: source,
  [messages + "/{id}"]: source,
  [messages + "/{id}/wsdl"]: source,
  [deliveries]: source,
  [deliveries + "/{id}"]: source,
  [deliveries + "/{id}/retry"]: source,
};
export const plan98Expected = [
  [messages, "get", "candidateOutboundMessagesList"],
  [messages + "/{id}", "get", "candidateOutboundMessagesGet"],
  [messages + "/{id}", "patch", "candidateOutboundMessagesUpdate"],
  [messages + "/{id}/wsdl", "get", "candidateOutboundMessagesWsdl"],
  [deliveries, "get", "candidateOutboundDeliveriesList"],
  [deliveries + "/{id}", "delete", "candidateOutboundDeliveriesDelete"],
  [deliveries + "/{id}/retry", "post", "candidateOutboundDeliveriesRetry"],
];
