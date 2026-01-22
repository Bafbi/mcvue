export type MetricsRegistry<TMetrics> = {
  get: () => TMetrics | null;
  register: (metrics: TMetrics) => void;
};

let metricsRegistry: unknown | null = null;

export const registerMetrics = <TMetrics>(metrics: TMetrics): void => {
  metricsRegistry = metrics;
};

export const getMetrics = <TMetrics>(): TMetrics | null => {
  return metricsRegistry as TMetrics | null;
};
