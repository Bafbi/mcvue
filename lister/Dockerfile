FROM oven/bun:1.3.6 AS deps

WORKDIR /app

COPY lister/package.json lister/bun.lock ./

RUN bun install --frozen-lockfile

FROM oven/bun:1.3.6 AS runtime

WORKDIR /app

COPY --from=deps --chown=bun:bun /app/node_modules ./node_modules
COPY --chown=bun:bun lister/package.json ./
COPY --chown=bun:bun lister/src ./src

ENV NODE_ENV=production

USER bun

CMD ["bun", "run", "src/index.ts"]
