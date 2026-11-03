using System.Runtime.InteropServices;

namespace Eegdb.Storage;

/// <summary>Read-only access to one immutable .edb segment.</summary>
public sealed class EDBFile : IDisposable
{
    private ulong handle;
    private bool disposed;
    private readonly object gate = new();

    public EDBFile(string path)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(path);
        Check(Native.Open(path, out handle, out var error), error);
    }

    public string ChannelsJson()
    {
        lock (gate)
        {
            Check(Native.Channels(Handle, out var result, out var error), error);
            return DecodeJson(result);
        }
    }

    public short[] ReadInt16(ushort channelId, ulong startIndex, ulong endIndex)
    {
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        return ReadSamples<short>(Native.ReadInt16, channelId, startIndex, endIndex, (p, a, n) => Marshal.Copy(p, a, 0, n));
    }

    public int[] ReadInt24(ushort channelId, ulong startIndex, ulong endIndex) =>
        ReadSamples<int>(Native.ReadInt24, channelId, startIndex, endIndex, (p, a, n) => Marshal.Copy(p, a, 0, n));
    public float[] ReadFloat32(ushort channelId, ulong startIndex, ulong endIndex) =>
        ReadSamples<float>(Native.ReadFloat32, channelId, startIndex, endIndex, (p, a, n) => Marshal.Copy(p, a, 0, n));
    public double[] ReadFloat64(ushort channelId, ulong startIndex, ulong endIndex) =>
        ReadSamples<double>(Native.ReadFloat64, channelId, startIndex, endIndex, (p, a, n) => Marshal.Copy(p, a, 0, n));
    public long[] ReadInt64(ushort channelId, ulong startIndex, ulong endIndex) =>
        ReadSamples<long>(Native.ReadInt64, channelId, startIndex, endIndex, (p, a, n) => Marshal.Copy(p, a, 0, n));

    private delegate int ReadNative(ulong handle, ushort channel, ulong start, ulong end, out IntPtr values, out nuint count, out IntPtr error);

    private T[] ReadSamples<T>(ReadNative read, ushort channelId, ulong startIndex, ulong endIndex, Action<IntPtr, T[], int> copy)
    {
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        lock (gate)
        {
            Check(read(Handle, channelId, startIndex, endIndex, out var values, out var count, out var error), error);
            try
            {
                if (count > int.MaxValue) throw new InvalidOperationException("Read result exceeds .NET array size.");
                var result = new T[(int)count];
                if (result.Length != 0) copy(values, result, result.Length);
                return result;
            }
            finally { if (values != IntPtr.Zero) Native.Free(values); }
        }
    }

    public void Dispose()
    {
        lock (gate)
        {
            if (disposed) return;
            disposed = true;
            if (handle == 0) return;
            var oldHandle = handle;
            handle = 0;
            Check(Native.Close(oldHandle, out var error), error);
        }
    }

    private ulong Handle => !disposed && handle != 0 ? handle : throw new ObjectDisposedException(nameof(EDBFile));

    private static string DecodeJson(IntPtr result)
    {
        try { return Marshal.PtrToStringUTF8(result) ?? throw new InvalidOperationException("Storage returned empty JSON."); }
        finally { if (result != IntPtr.Zero) Native.Free(result); }
    }

    private static void Check(int status, IntPtr error)
    {
        if (status == 0) return;
        try
        {
            throw new InvalidOperationException(error == IntPtr.Zero
                ? "EEGDB EDB read failed."
                : Marshal.PtrToStringUTF8(error) ?? "EEGDB EDB read failed.");
        }
        finally { if (error != IntPtr.Zero) Native.Free(error); }
    }

    private static class Native
    {
        private const string Library = "eegdb-storage";

        [DllImport(Library, EntryPoint = "eegdb_edb_open", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Open([MarshalAs(UnmanagedType.LPUTF8Str)] string path, out ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_close", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Close(ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_channels_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Channels(ulong handle, out IntPtr json, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_read_int16", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt16(ulong handle, ushort channel, ulong start, ulong end,
            out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_read_int24", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt24(ulong handle, ushort channel, ulong start, ulong end,
            out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_read_float32", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadFloat32(ulong handle, ushort channel, ulong start, ulong end,
            out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_read_float64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadFloat64(ulong handle, ushort channel, ulong start, ulong end,
            out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_edb_read_int64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt64(ulong handle, ushort channel, ulong start, ulong end,
            out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_free", CallingConvention = CallingConvention.Cdecl)]
        internal static extern void Free(IntPtr value);
    }
}
