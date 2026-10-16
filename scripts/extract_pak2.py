"""
UE4 Pak 文件解析器 - 针对洛克王国世界
Pak version 11, AES-256-ECB 加密索引
"""
import struct
import os
import sys
import zlib
from pathlib import Path
from Crypto.Cipher import AES

PAK_MAGIC = 0x5A6F12E1

def aes_decrypt_ecb(data, key):
    cipher = AES.new(key, AES.MODE_ECB)
    return cipher.decrypt(data)


def find_magic(data, start_from_end=True):
    """在数据中查找 pak magic"""
    magic = b'\xE1\x12\x6F\x5A'  # 小端序 0x5A6F12E1
    if start_from_end:
        pos = data.rfind(magic)
    else:
        pos = data.find(magic)
    return pos


def parse_pak(pak_path, aes_key):
    entries = {}
    
    with open(pak_path, 'rb') as f:
        data = f.read()
    
    fsize = len(data)
    print(f"  File size: {fsize} bytes")
    
    # 找 magic
    magic_pos = data.rfind(b'\xE1\x12\x6F\x5A')
    if magic_pos < 0:
        print("  Magic not found!")
        return entries
    
    print(f"  Magic at offset: {magic_pos} (0x{magic_pos:08X})")
    
    # 解析 footer
    idx = magic_pos
    magic = struct.unpack_from('<I', data, idx)[0]
    version = struct.unpack_from('<I', data, idx + 4)[0]
    index_offset = struct.unpack_from('<Q', data, idx + 8)[0]
    index_size = struct.unpack_from('<Q', data, idx + 16)[0]
    # index_hash = data[idx+24:idx+44] (20 bytes SHA1)
    
    print(f"  Version: {version}")
    print(f"  Index offset: {index_offset} (0x{index_offset:08X})")
    print(f"  Index size: {index_size} (0x{index_size:08X})")
    
    if index_offset >= fsize or index_size == 0 or index_offset + index_size > fsize:
        print("  Invalid index offset/size")
        return entries
    
    # 读取索引
    index_data = data[index_offset:index_offset + index_size]
    
    # 尝试 AES 解密
    if aes_key and len(index_data) % 16 == 0:
        try:
            decrypted = aes_decrypt_ecb(index_data, aes_key)
            # 验证: 前 4 字节应该是 mount point 字符串长度
            mp_len = struct.unpack_from('<i', decrypted, 0)[0]
            if 0 < mp_len < 1000 and mp_len + 4 < len(decrypted):
                mp_str = decrypted[4:4+mp_len].rstrip(b'\x00')
                # 检查是否是合理的 mount point
                if mp_str and all(32 <= c < 127 or c == 0 for c in mp_str):
                    mp_str_safe = mp_str.decode('ascii', errors='replace')
                    if '/' in mp_str_safe or '\\' in mp_str_safe:
                        print(f"  Index decrypted OK! Mount point: {mp_str_safe}")
                        index_data = decrypted
        except Exception as e:
            print(f"  AES decrypt error: {e}")
    
    # 解析索引
    pos = 0
    
    # Mount point
    if pos + 4 > len(index_data):
        return entries
    mp_len = struct.unpack_from('<i', index_data, pos)[0]
    pos += 4
    if mp_len > 0:
        mount_point = index_data[pos:pos+mp_len].rstrip(b'\x00').decode('utf-8', errors='replace')
        pos += mp_len
    elif mp_len < 0:
        mp_len = -mp_len
        mount_point = index_data[pos:pos+mp_len*2].rstrip(b'\x00\x00').decode('utf-16-le', errors='replace')
        pos += mp_len * 2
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
    # FPakEntry (pak version 11):
    #   - Offset: uint64
    #   - CompressedSize: uint64
    #   - UncompressedSize: uint64
    #   - CompressionMethodIndex: uint32
    #   - Timestamp: uint32  (or uint64?)
    #   - Hash: 20 bytes (SHA1)
    #   - ... flags, etc.
    #
    # 实际计算: 8+8+8+4+4+20 = 52 bytes (可能还有其他字段)
    
    for i in range(entry_count):
        if pos + 4 > len(index_data):
            break
        
        # 文件名长度
        name_len = struct.unpack_from('<i', index_data, pos)[0]
        pos += 4
        
        if abs(name_len) > 2000 or pos + abs(name_len) > len(index_data):
            print(f"  Invalid name_len {name_len} at entry {i}, pos {pos}")
            break
        
        if name_len > 0:
            name = index_data[pos:pos+name_len].rstrip(b'\x00').decode('utf-8', errors='replace')
            pos += name_len
        elif name_len < 0:
            name_len = -name_len
            name = index_data[pos:pos+name_len*2].rstrip(b'\x00\x00').decode('utf-16-le', errors='replace')
            pos += name_len * 2
        else:
            name = ''
            continue
        
        if pos + 52 > len(index_data):
            break
        
        offset = struct.unpack_from('<Q', index_data, pos)[0]
        comp_size = struct.unpack_from('<Q', index_data, pos + 8)[0]
        uncomp_size = struct.unpack_from('<Q', index_data, pos + 16)[0]
        comp_method = struct.unpack_from('<I', index_data, pos + 24)[0]
        
        entries[name] = {
            'offset': offset,
            'comp_size': comp_size,
            'uncomp_size': uncomp_size,
            'comp_method': comp_method,
        }
        
        # 跳过剩余字段: hash(20) + 其他
        # PakEntry 的大小因版本而异, 这里保守估计
        pos += 52  # 粗略估计
    
    print(f"  Parsed {len(entries)} entries")
    
    return data, entries


def extract_entry(data, info, aes_key):
    offset = info['offset']
    comp_size = info['comp_size']
    uncomp_size = info['uncomp_size']
    comp_method = info['comp_method']
    
    chunk = data[offset:offset + comp_size]
    
    # AES 解密(只有完整块才解密)
    if aes_key and comp_size >= 16 and comp_size % 16 == 0:
        try:
            chunk = aes_decrypt_ecb(chunk, aes_key)
        except:
            pass
    
    # 解压
    if comp_method == 0:  # None
        return chunk[:uncomp_size] if uncomp_size else chunk
    elif comp_method == 1:  # Zlib
        try:
            return zlib.decompress(chunk)[:uncomp_size]
        except:
            return chunk
    else:
        # 未知压缩方式
        return chunk


def main():
    if len(sys.argv) < 4:
        print("用法: python extract_pak2.py <paks_dir> <out_dir> <aes_key_hex>")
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
    
    all_entries = {}
    all_data = {}  # pak_path -> file data
    
    # 解析所有 pak,后面的覆盖前面的
    for pak_file in pak_files:
        print(f"解析: {pak_file.name}")
        try:
            data, entries = parse_pak(str(pak_file), aes_key)
            for name, info in entries.items():
                all_entries[name] = (pak_file, info)
            all_data[str(pak_file)] = data
        except Exception as e:
            print(f"  错误: {e}")
            import traceback
            traceback.print_exc()
    
    print(f"\n共 {len(all_entries)} 个唯一文件")
    
    # 看看前几个文件名
    names = sorted(all_entries.keys())[:10]
    print("前 10 个文件:")
    for n in names:
        info = all_entries[n][1]
        print(f"  {n} (comp={info['comp_method']}, size={info['uncomp_size']})")
    
    # 提取目标文件
    total = 0
    for name, (pak_file, info) in all_entries.items():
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
            data = all_data[str(pak_file)]
            content = extract_entry(data, info, aes_key)
            if content:
                with open(out_path, 'wb') as f:
                    f.write(content)
                total += 1
                print(f"  提取: {name}")
        except Exception as e:
            print(f"  提取失败 {name}: {e}")
    
    print(f"\n完成! 共提取 {total} 个文件到 {out_dir}")


if __name__ == '__main__':
    main()
