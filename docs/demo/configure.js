// Points a freshly created project's bffgen.config.json at backends.js and adds one aggregate.
// usage: node configure.js bffgen.config.json
const fs = require('fs');
const file = process.argv[2];
const config = JSON.parse(fs.readFileSync(file, 'utf8'));
const backend = (name, port) => ({
  name, baseUrl: `http://localhost:${port}/api`, timeout: 2000, retries: 1,
  endpoints: [{ name: `list_${name}`, method: 'GET', path: `/${name}`, exposeAs: `/api/${name}` }],
});
config.backends = [backend('users', 4001), backend('orders', 4002), backend('products', 4003)];
config.aggregates = [{
  name: 'dashboard', exposeAs: '/api/dashboard/:id', sources: [
    { backend: 'users', path: '/users/:id', as: 'user', required: true },
    { backend: 'orders', path: '/orders?userId=:id', as: 'orders' },
    { backend: 'products', path: '/products', as: 'products' },
  ],
}];
fs.writeFileSync(file, JSON.stringify(config, null, 2) + '\n');
