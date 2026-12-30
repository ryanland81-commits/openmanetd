// =============================================================================
// useBatteryStatus — shared battery polling
// =============================================================================
//
// Joins BatteryService.GetBatteryStatus with /battery/details, which carries
// what the battery.v1 messages have no field for (board temperature, time
// left, shutdown countdown). Without the details the battery still shows.

import { useEffect, useState } from 'react';
import { createClient } from '@connectrpc/connect';
import { baseUrl, transport } from '../services/connectClient.js';
import { BatteryService } from '../gen/openmanet/battery/v1/battery_service_pb.js';
import { createPollStore } from '../services/pollStore.js';

const batteryClient = createClient(BatteryService, transport);

async function fetchDetails() {
  try {
    const resp = await fetch(`${baseUrl}/battery/details`);
    return resp.ok ? await resp.json() : null;
  } catch {
    return null;
  }
}

// A failed status call throws, so the store keeps the last snapshot. Its
// receivedAtMs lets batteryView say that the reading is old.
const store = createPollStore(async () => {
  const status = await batteryClient.getBatteryStatus({});
  const details = await fetchDetails();
  return { status, details, receivedAtMs: Date.now() };
});

export function useBatteryStatus(intervalMs) {
  const [data, setData] = useState(() => store.getSnapshot());

  useEffect(() => store.subscribe(intervalMs, setData), [intervalMs]);

  return data;
}
