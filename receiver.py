"""Local signed webhook receiver for manual delivery testing."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import hashlib
import hmac
import os

secret = os.environ.get('WEBHOOK_SECRET', '')
if len(secret) < 16:
    raise SystemExit('Set WEBHOOK_SECRET (at least 16 characters)')

class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        try:
            length = int(self.headers.get('Content-Length', '0'))
        except ValueError:
            self.send_error(400)
            return
        if length < 0 or length > 65536:
            self.send_error(413)
            return
        payload = self.rfile.read(length)
        expected = 'sha256=' + hmac.new(secret.encode(), payload, hashlib.sha256).hexdigest()
        if not hmac.compare_digest(expected, self.headers.get('X-Webhook-Signature', '')):
            self.send_error(401)
            return
        print('Verified delivery:', self.headers.get('X-Delivery-ID'), payload.decode(), flush=True)
        self.send_response(204)
        self.end_headers()

print('Local receiver listening on 127.0.0.1:9090', flush=True)
HTTPServer(('127.0.0.1', 9090), Receiver).serve_forever()
