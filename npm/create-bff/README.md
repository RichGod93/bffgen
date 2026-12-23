# create-bff

Create a Backend-for-Frontend (BFF) service with [bffgen](https://github.com/RichGod93/bffgen):

```bash
npm create bff my-bff
# or
pnpm create bff my-bff
yarn create bff my-bff
```

This runs `bffgen init my-bff`, which asks for the language and framework (Node.js Express or
Fastify, Python FastAPI, Go), the package manager, CORS origins and middleware. The package manager
you ran it with is the default. Leave out the name and it asks for one.

Pass `bffgen init` flags after `--`:

```bash
npm create bff my-bff -- --lang nodejs-fastify --no-tui
```

`create-bff` X.Y.Z runs `bffgen` X.Y.Z. To keep using bffgen in the project (`bffgen generate`,
`bffgen add-route`), install it: `npm i -D bffgen`, or `npx bffgen <command>`.

Documentation, options and the generated project layout: <https://github.com/RichGod93/bffgen#readme>.

MIT licensed.
