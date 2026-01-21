FROM oven/bun:1.3.6 AS deps

WORKDIR /app

COPY lister/package.json lister/bun.lock ./

RUN bun install --frozen-lockfile

FROM oven/bun:1.3.6 AS runtime

WORKDIR /app

COPY --from=deps /app/node_modules ./node_modules
COPY lister/package.json ./
COPY lister/src ./src

ENV NODE_ENV=production

CMD ["bun", "run", "src/index.ts"]
