package dev.deckmon;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class Snap {
    String host, os, kernel, cpuModel, iface;
    long uptime, memTotal, memUsed, swapTotal, swapUsed, vramUsed, vramTotal;
    float cpu, gpu = -1, tempCpu = Float.NaN, tempGpu = Float.NaN, tempNvme = Float.NaN;
    float[] cores = new float[0];
    float[] load = new float[3];
    int mhz, procs;
    double rx, tx, dr, dw;
    String[] diskName = new String[0];
    long[] diskUsed = new long[0], diskTotal = new long[0];
    String[] topName = new String[0];
    float[] topCpu = new float[0];
    long[] topMem = new long[0];
    String topKind = "procs";

    static Snap parse(JSONObject o) throws JSONException {
        Snap s = new Snap();
        s.host = o.optString("host", "?");
        s.os = o.optString("os", "Linux");
        s.kernel = o.optString("kernel", "");
        s.cpuModel = o.optString("cpu_model", "");
        s.iface = o.optString("iface", "");
        s.uptime = o.optLong("uptime");
        s.cpu = (float) o.optDouble("cpu", 0);
        s.mhz = o.optInt("mhz");
        s.procs = o.optInt("procs");
        s.memTotal = o.optLong("mem_total");
        s.memUsed = o.optLong("mem_used");
        s.swapTotal = o.optLong("swap_total");
        s.swapUsed = o.optLong("swap_used");
        s.vramUsed = o.optLong("vram_used");
        s.vramTotal = o.optLong("vram_total");
        s.gpu = (float) o.optDouble("gpu", -1);
        s.tempCpu = (float) o.optDouble("temp_cpu", Double.NaN);
        s.tempGpu = (float) o.optDouble("temp_gpu", Double.NaN);
        s.tempNvme = (float) o.optDouble("temp_nvme", Double.NaN);
        s.rx = o.optDouble("rx", 0);
        s.tx = o.optDouble("tx", 0);
        s.dr = o.optDouble("dr", 0);
        s.dw = o.optDouble("dw", 0);
        JSONArray a = o.optJSONArray("cores");
        if (a != null) {
            s.cores = new float[a.length()];
            for (int i = 0; i < a.length(); i++) s.cores[i] = (float) a.optDouble(i, 0);
        }
        a = o.optJSONArray("load");
        if (a != null) for (int i = 0; i < Math.min(3, a.length()); i++) s.load[i] = (float) a.optDouble(i, 0);
        a = o.optJSONArray("disks");
        if (a != null) {
            int n = a.length();
            s.diskName = new String[n]; s.diskUsed = new long[n]; s.diskTotal = new long[n];
            for (int i = 0; i < n; i++) {
                JSONObject d = a.getJSONObject(i);
                s.diskName[i] = d.optString("m");
                s.diskUsed[i] = d.optLong("used");
                s.diskTotal[i] = d.optLong("total");
            }
        }
        a = o.optJSONArray("top");
        if (a != null) {
            int n = a.length();
            s.topName = new String[n]; s.topCpu = new float[n]; s.topMem = new long[n];
            for (int i = 0; i < n; i++) {
                JSONObject d = a.getJSONObject(i);
                s.topName[i] = d.optString("n");
                s.topCpu[i] = (float) d.optDouble("cpu", 0);
                s.topMem[i] = d.optLong("mem");
            }
        }
        s.topKind = o.optString("top_kind", "procs");
        return s;
    }
}
