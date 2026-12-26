const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const net = require('node:net');

const responseServer = https.createServer({
    key: fs.readFileSync('/fixture/key.pem'),
    cert: fs.readFileSync('/fixture/cert.pem'),
}, (request, response) => {
    const chatgpt = request.headers.host === 'chatgpt.com:443';
    const authority = chatgpt ? 'chatgpt.com:443' : 'api.openai.com:443';
    const path = chatgpt ? '/backend-api/codex/responses' : '/v1/responses';
    const authorization = chatgpt ? 'Bearer fixture-chatgpt-access' : 'Bearer fixture-api-key';
    const account = chatgpt ? 'fixture-account' : undefined;
    if (request.method !== 'POST' || request.url !== path || request.headers.host !== authority) {
        response.writeHead(404).end();
        return;
    }
    if (request.headers.authorization !== authorization || request.headers['chatgpt-account-id'] !== account) {
        response.writeHead(401).end();
        return;
    }

    request.resume();
    request.on('end', () => {
        const text = 'Resposta de teste pelo proxy';
        const item = { id: 'msg_fixture', type: 'message', role: 'assistant',
            status: 'completed', content: [{ type: 'output_text', text, annotations: [] }] };
        const completed = { id: 'resp_fixture', object: 'response', status: 'completed',
            output: [item], usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 } };
        const events = [
            { type: 'response.created', response: { ...completed, status: 'in_progress', output: [] } },
            { type: 'response.output_item.added', output_index: 0, item: { ...item, content: [], status: 'in_progress' } },
            { type: 'response.output_text.delta', item_id: item.id, output_index: 0, content_index: 0, delta: text },
            { type: 'response.output_item.done', output_index: 0, item },
            { type: 'response.completed', response: completed },
        ];
        response.writeHead(200, { 'Content-Type': 'text/event-stream' });
        for (const event of events) {
            response.write(`event: ${event.type}\ndata: ${JSON.stringify(event)}\n\n`);
        }
        response.end();
    });
}).listen(8443, '127.0.0.1');

const forwardProxy = http.createServer((request, response) => response.writeHead(403).end());
forwardProxy.on('connect', (request, client, head) => {
    if (!['api.openai.com:443', 'chatgpt.com:443'].includes(request.url)) {
        client.end('HTTP/1.1 403 Forbidden\r\n\r\n');
        return;
    }
    const server = net.connect(responseServer.address().port, '127.0.0.1', () => {
        client.write('HTTP/1.1 200 Connection Established\r\n\r\n');
        server.write(head);
        client.pipe(server).pipe(client);
    });
    server.on('error', () => client.destroy());
    client.on('error', () => server.destroy());
});
forwardProxy.listen(8080, '0.0.0.0');
