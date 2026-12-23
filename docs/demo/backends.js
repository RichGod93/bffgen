// Three demo backends for the README recording (docs/demo/demo.tape): users :4001, orders :4002,
// products :4003, each answering under /api with a little sample data.
const http = require('http');

const data = {
  users: { 1: { id: 1, name: 'Ada Obi', email: 'ada@example.com' } },
  orders: [{ id: 101, userId: 1, total: 42.5, status: 'shipped' }, { id: 102, userId: 1, total: 12, status: 'pending' }],
  products: [{ id: 7, name: 'Keyboard', price: 35 }, { id: 9, name: 'Mouse', price: 7.5 }],
};

const serve = (port, handler) => http.createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost');
  const body = handler(url);
  res.writeHead(body ? 200 : 404, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body || { error: 'not found' }));
}).listen(port);

serve(4001, (u) => data.users[u.pathname.split('/').pop()]);
serve(4002, (u) => data.orders.filter((o) => String(o.userId) === u.searchParams.get('userId')));
serve(4003, () => data.products);
