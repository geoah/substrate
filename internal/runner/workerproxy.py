# The shipped Google clients explicitly disable ambient HTTP proxies. Tunnel
# direct stdlib connections too, preserving the original TLS peer name. This
# adapter is for compatibility only. The worker's kernel gate still admits
# just the listener even if a body replaces socket.create_connection.
def _worker_proxy():
    import http.client
    import os
    import socket
    import urllib.parse

    proxy = urllib.parse.urlsplit(os.environ["HTTPS_PROXY"])
    endpoint = (proxy.hostname, proxy.port)
    direct = socket.create_connection
    alias = os.environ.pop("SUBSTRATE_RELAY_ALIAS", "")
    if alias:
        ip, port = alias.split(":")
        relay = (ip, int(port))
        original = socket.socket.connect

        # Some WebSocket clients open their own socket and ignore HTTP
        # proxy settings. The listener checks the request independently.
        def relay_connect(sock, address):
            return original(sock, endpoint if address == relay else address)

        socket.socket.connect = relay_connect
    else:
        relay = None

    def connect(address, timeout=socket._GLOBAL_DEFAULT_TIMEOUT,
                source_address=None, **kwargs):
        host, port = address
        if (host, int(port)) == relay:
            return direct(endpoint, timeout, source_address, **kwargs)
        if (host, int(port)) == endpoint:
            return direct(address, timeout, source_address, **kwargs)
        tunnel = http.client.HTTPConnection(*endpoint, timeout=timeout,
                                            source_address=source_address)
        tunnel.set_tunnel(host, int(port))
        tunnel.connect()
        sock, tunnel.sock = tunnel.sock, None
        return sock

    socket.create_connection = connect


_worker_proxy()
