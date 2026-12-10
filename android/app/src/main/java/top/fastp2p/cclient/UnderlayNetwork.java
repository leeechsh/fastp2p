package top.fastp2p.cclient;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.RouteInfo;
import android.os.SystemClock;

import java.net.Inet4Address;
import java.net.NetworkInterface;
import java.net.SocketException;

/** Supplies per-family egress to native peer sockets on the client's step thread. */
final class UnderlayNetwork {
    private final ConnectivityManager cm;
    private final boolean system;
    private long next;
    UnderlayNetwork(Context ctx, boolean system) {
        cm = ctx.getSystemService(ConnectivityManager.class);
        this.system = system;
    }

    @SuppressWarnings("deprecation") // Poll networks visible to this app, including non-default WANs.
    void refresh() {
        if (system) {
            if (next == 0) {
                NativeClient.setUnderlayNetwork(-1, 0L, 0);
                next = Long.MAX_VALUE;
            }
            return;
        }
        long now = SystemClock.elapsedRealtime();
        if (now < next) return;
        next = now + 2000L;
        long[] handles = new long[2];
        int[] indices = new int[2], scores = {-1, -1};
        Network active = cm.getActiveNetwork();
        for (Network net : cm.getAllNetworks()) {
            NetworkCapabilities caps = cm.getNetworkCapabilities(net);
            if (caps == null || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
                    || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue;
            LinkProperties link = cm.getLinkProperties(net);
            if (link == null) continue;
            int score = (net.equals(active) ? 4 : 0)
                    + (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) ? 2 : 0)
                    + (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) ? 1 : 0);
            long handle = net.getNetworkHandle();
            for (RouteInfo route : link.getRoutes()) {
                if (!route.isDefaultRoute()) continue;
                int f = route.getDestination().getAddress() instanceof Inet4Address ? 0 : 1;
                if (score < scores[f] || (score == scores[f] && handle >= handles[f])) continue;
                String name = route.getInterface();
                if (name == null) name = link.getInterfaceName();
                if (name == null) continue;
                try {
                    NetworkInterface iface = NetworkInterface.getByName(name);
                    if (iface == null || iface.getIndex() <= 0) continue;
                    scores[f] = score;
                    indices[f] = iface.getIndex();
                    handles[f] = handle;
                } catch (SocketException ignored) { /* Link disappeared during handover. */ }
            }
        }
        for (int f = 0; f < 2; ++f)
            NativeClient.setUnderlayNetwork(f, handles[f], indices[f]);
    }
}
