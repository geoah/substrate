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

    def connect(address, timeout=socket._GLOBAL_DEFAULT_TIMEOUT,
                source_address=None, **kwargs):
        host, port = address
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
