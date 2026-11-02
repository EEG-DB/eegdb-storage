using System.Runtime.InteropServices;

namespace Eegdb.Storage;

public sealed class Storage : IDisposable
{
    private ulong handle;
    private bool disposed;

    public Storage(string path)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(path);
        Check(Native.Open(path, out handle, out var error), error);
    }

    public void CreateStudyJson(string json)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(json);
        Check(Native.CreateStudyJson(Handle, json, out var error), error);
    }

    public void WriteInt16(string studyId, ushort channelId, ulong startIndex, short[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        Check(Native.WriteInt16(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public short[] ReadInt16(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        Check(Native.ReadInt16(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            if (count > int.MaxValue) throw new InvalidOperationException("Read result exceeds .NET array size.");
            var result = new short[(int)count];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally
        {
            if (buffer != IntPtr.Zero) Native.Free(buffer);
        }
    }

    public void Flush(string studyId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        Check(Native.Flush(Handle, studyId, out var error), error);
    }

    public void Dispose()
    {
        if (disposed) return;
        disposed = true;
        if (handle == 0) return;
        var oldHandle = handle;
        handle = 0;
        Check(Native.Close(oldHandle, out var error), error);
    }

    private ulong Handle => !disposed && handle != 0 ? handle : throw new ObjectDisposedException(nameof(Storage));

    private static void Check(int status, IntPtr error)
    {
        if (status == 0) return;
        try
        {
            throw new InvalidOperationException(error == IntPtr.Zero
                ? "EEGDB storage operation failed."
                : Marshal.PtrToStringUTF8(error) ?? "EEGDB storage operation failed.");
        }
        finally
        {
            if (error != IntPtr.Zero) Native.Free(error);
        }
    }

    private static class Native
    {
        private const string Library = "eegdb-storage";

        [DllImport(Library, EntryPoint = "eegdb_storage_open", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Open([MarshalAs(UnmanagedType.LPUTF8Str)] string path, out ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_close", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Close(ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_create_study_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CreateStudyJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string json, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_int16", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteInt16(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, short[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_int16", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt16(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_flush", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Flush(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_free", CallingConvention = CallingConvention.Cdecl)]
        internal static extern void Free(IntPtr value);
    }
}
