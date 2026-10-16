"""
UE4 Pak 文件解析器 - 只提取 Bin 配置文件
支持 AES 解密和 zlib/zstd 解压
"""
import struct
import os
import sys
import zlib
from pathlib import Path
from Crypto.Cipher import AES

PAK_MAGIC = 0x5A6F12E1
COMPRESSION_NONE = 0x0
COMPRESSION_ZLIB = 0x1
COMPRESSION_GZIP = 0x2
COMPRESSION_CUSTOM = 0xF
COMPRESSION_OODLE = 0xB
COMPRESSION_LZ4 = 0xD
COMPRESSION_ZSTD = 0xE


def aes_decrypt_ecb(data, key):
    """AES-ECB 解密"""
    cipher = AES.new(key, AES.MODE_ECB)
    return cipher.decrypt(data)


def read_fstring(data, pos):
    """读取 UE 字符串: UTF-16 带长度"""
    if pos + 4 > len(data):
        return '', pos
    length = struct.unpack_from('<i', data, pos)[0]
    pos += 4
    if length == 0:
        return '', pos
    if length > 0:
        # UTF-8 (ASCII)
        s = data[pos:pos+length].rstrip(b'\x00').decode('utf-8', errors='replace')
        pos += length
    else:
        # UTF-16 (length is negative)
        length = -length
        s = data[pos:pos+length*2].rstrip(b'\x00\x00').decode('utf-16-le', errors='replace')
        pos += length * 2
    return s, pos


def parse_pak(pak_path, aes_key):
    """解析单个 pak 文件，返回 {path: (offset, size, comp_size, comp_method, hash)}"""
    entries = {}
    fsize = os.path.getsize(pak_path)
    
    with open(pak_path, 'rb') as f:
        # 读 footer
        # FPakInfo: magic(4) + version(4) + index_offset(8) + index_size(8) + index_hash(20)
        # 实际 FPakFile::FArchiveFooter 大小随版本变化
        # Version 8: 4+4+8+8+20 = 44 bytes (无 encrypted_index 标志)
        # Version 9+: 有 encrypted_index 标志(1 byte) + 可能的其他字段
        
        # 尝试从文件末尾向前扫描找 magic
        found = False
        for footer_size in [44, 45, 52, 53, 60, 68, 76, 84, 100, 120]:
            if fsize <= footer_size:
                continue
            f.seek(-footer_size, 2)
            footer = f.read(footer_size)
            for offset in range(footer_size - 4):
                magic = struct.unpack_from('<I', footer, offset)[0]
                if magic == PAK_MAGIC:
                    print(f"  Found magic at footer offset {offset}, footer size {footer_size}")
                    # 解析 footer
                    idx = offset
                    version = struct.unpack_from('<I', footer, idx + 4)[0]
                    index_offset = struct.unpack_from('<Q', footer, idx + 8)[0]
                    index_size = struct.unpack_from('<Q', footer, idx + 16)[0]
                    print(f"  Version: {version}, index offset: {index_offset}, index size: {index_size}")
                    if index_offset < fsize and index_size > 0 and index_size < 100*1024*1024:
                        found = True
                        break
            if found:
                break
        
        if not found:
            print("  Could not find pak magic in footer")
            return entries
        
        # 读取索引
        f.seek(index_offset)
        index_data = f.read(index_size)
        
        # 尝试 AES 解密索引
        if aes_key and len(index_data) % 16 == 0:
            try:
                decrypted = aes_decrypt_ecb(index_data, aes_key)
                # 验证解密结果:检查 mount point 字符串是否合理
                if len(decrypted) >= 8:
                    test_len = struct.unpack_from('<I', decrypted, 0)[0]
                    if 0 < test_len < 1000 and test_len < len(decrypted) - 4:
                        test_str = decrypted[4:4+test_len]
                        # mount point 通常是 /Game/ 或 /NRC/ 开头
                        if b'/' in test_str and all(32 <= c < 127 for c in test_str if c != 0):
                            print(f"  Index decrypted OK, mount point len: {test_len}")
                            index_data = decrypted
            except:
                pass
        
        # 解析索引
        pos = 0
        
        # Mount point
        mount_point_len = struct.unpack_from('<i', index_data, pos)[0]
        pos += 4
        if mount_point_len > 0:
            mount_point = index_data[pos:pos+mount_point_len].rstrip(b'\x00').decode('utf-8', errors='replace')
            pos += mount_point_len
        else:
            mount_point = ''
        print(f"  Mount point: {mount_point}")
        
        # Entry count
        if pos + 4 > len(index_data):
            return entries
        entry_count = struct.unpack_from('<I', index_data, pos)[0]
        pos += 4
        print(f"  Entry count: {entry_count}")
        
        # 解析每个 entry
        for i in range(entry_count):
            if pos + 4 > len(index_data):
                break
            
            # 文件名
            name_len = struct.unpack_from('<i', index_data, pos)[0]
            pos += 4
            if abs(name_len) > 1000 or pos + abs(name_len) > len(index_data):
                break
            
            if name_len > 0:
                name = index_data[pos:pos+name_len].rstrip(b'\x00').decode('utf-8', errors='replace')
                pos += name_len
            elif name_len < 0:
                name = index_data[pos:pos+(-name_len)*2].rstrip(b'\x00\x00').decode('utf-16-le', errors='replace')
                pos += (-name_len) * 2
            else:
                name = ''
            
            if pos + 40 > len(index_data):
                break
            
            # FPakEntry
            # Offset(8) + CompressedSize(8) + UncompressedSize(8) +
            # CompressionMethodIndex(4) + ... + Hash(20)
            offset = struct.unpack_from('<Q', index_data, pos)[0]
            comp_size = struct.unpack_from('<Q', index_data, pos + 8)[0]
            uncomp_size = struct.unpack_from('<Q', index_data, pos + 16)[0]
            comp_method = struct.unpack_from('<I', index_data, pos + 24)[0]
            
            # 跳过剩余字段 (hash 20 bytes + 其他 flags/timestamp)
            # 大约 20(hash) + 4(flags) + 8(timestamp) = 32
            pos += 56  # 粗略估计
            
            entries[name] = (offset, comp_size, uncomp_size, comp_method)
    
    return entries


def extract_entry(pak_path, offset, comp_size, uncomp_size, comp_method, aes_key):
    """提取单个文件"""
    with open(pak_path, 'rb') as f:
        f.seek(offset)
        data = f.read(comp_size)
    
    # AES 解密
    if aes_key and comp_size % 16 == 0:
        try:
            data = aes_decrypt_ecb(data, aes_key)
        except:
            pass
    
    # 解压
    if comp_method == COMPRESSION_NONE:
        return data[:uncomp_size] if uncomp_size else data
    elif comp_method == COMPRESSION_ZLIB:
        try:
            return zlib.decompress(data)[:uncomp_size]
        except:
            return data
    elif comp_method == COMPRESSION_GZIP:
        import gzip
        try:
            return gzip.decompress(data)[:uncomp_size]
        except:
            return data
    elif comp_method == COMPRESSION_ZSTD:
        try:
            import zstandard
            return zstandard.ZstdDecompressor().decompress(data)[:uncomp_size]
        except:
            return data
    else:
        # 未知压缩方式,尝试直接返回
        return data


def main():
    if len(sys.argv) < 4:
        print("用法: python extract_pak.py <paks_dir> <out_dir> <aes_key_hex>")
        sys.exit(1)
    
    paks_dir = sys.argv[1]
    out_dir = sys.argv[2]
    aes_key_hex = sys.argv[3]
    
    if aes_key_hex.startswith('0x'):
        aes_key_hex = aes_key_hex[2:]
    
    aes_key = bytes.fromhex(aes_key_hex)
    print(f"AES key: {aes_key_hex[:16]}...")
    
    target_prefixes = [
        'NRC/Content/ScriptC/Data/Bin/BinDataCompressed/',
        'NRC/Content/ScriptC/Data/Bin/BinConf/',
        'NRC/Content/ScriptC/Data/Bin/BinLocalize/dev_CN/',
        'NRC/Content/ScriptC/Data/PB/',
    ]
    
    pak_files = sorted(Path(paks_dir).glob('*.pak'))
    print(f"找到 {len(pak_files)} 个 pak 文件\n")
    
    total_extracted = 0
    all_entries = {}  # path -> (pak_file, offset, comp_size, uncomp_size, comp_method)
    
    # 收集所有 pak 的索引(后面的 pak 覆盖前面的,即 patch 优先)
    for pak_file in pak_files:
        print(f"解析: {pak_file.name}")
        try:
            entries = parse_pak(str(pak_file), aes_key)
            print(f"  条目: {len(entries)}")
            for name, info in entries.items():
                all_entries[name] = (pak_file,) + info
        except Exception as e:
            print(f"  错误: {e}")
    
    print(f"\n共 {len(all_entries)} 个唯一文件")
    
    # 提取目标文件
    for name, (pak_file, offset, comp_size, uncomp_size, comp_method) in all_entries.items():
        matched = False
        for prefix in target_prefixes:
            if name.startswith(prefix):
                matched = True
                break
        if not matched:
            continue
        
        if not (name.endswith('.bytes') or name.endswith('.non') or name.endswith('.pb')):
            continue
        
        out_path = Path(out_dir) / name
        out_path.parent.mkdir(parents=True, exist_ok=True)
        
        try:
            data = extract_entry(str(pak_file), offset, comp_size, uncomp_size, comp_method, aes_key)
            if data:
                with open(out_path, 'wb') as f:
                    f.write(data)
                total_extracted += 1
                if total_extracted % 20 == 0:
                    print(f"  已提取 {total_extracted}: {name}")
        except Exception as e:
            print(f"  提取失败 {name}: {e}")
    
    print(f"\n完成! 共提取 {total_extracted} 个文件到 {out_dir}")


if __name__ == '__main__':
    main()
