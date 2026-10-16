"""
简化版 UE4 pak 文件解包工具，只提取 Bin 配置文件。
只处理 AES 加密的 pak，用于获取 NPC_REFRESH_CONTENT_CONF 等 Bin 数据。
"""
import struct
import os
import sys
from pathlib import Path

MAGIC = 0x5A6F12E1  # PakFile_Magic
COMPRESSION_NONE = 0
COMPRESSION_ZLIB = 1
COMPRESSION_OODLE = 11  # Oodle

AES_BLOCK_SIZE = 16

def xor_bytes(a, b):
    return bytes(x ^ y for x, y in zip(a, b))

def aes_ecb_decrypt(data, key):
    """简单的 AES-ECB 解密，使用 pycryptodome 或回退到纯 Python"""
    try:
        from Crypto.Cipher import AES
        cipher = AES.new(key, AES.MODE_ECB)
        return cipher.decrypt(data)
    except ImportError:
        # 没有 pycryptodome 时用一个简化实现（不对，AES 很复杂）
        raise RuntimeError("需要安装 pycryptodome: pip install pycryptodome")


def read_pak_index(pak_path, aes_key):
    """读取 pak 文件的索引，返回 {虚拟路径: (offset, size, compressed_size, compression)}"""
    entries = {}
    
    with open(pak_path, 'rb') as f:
        fsize = os.path.getsize(pak_path)
        
        # 读 footer:从文件末尾往前找
        # FPakFile::FArchiveFooter
        # Magic(4) + Version(4) + IndexOffset(8) + IndexSize(8) + IndexHash(20)
        # 实际更复杂,先尝试从末尾读 footer
        f.seek(-44, 2)  # 4 + 4 + 8 + 8 + 20 = 44
        footer_data = f.read(44)
        
        magic = struct.unpack_from('<I', footer_data, 0)[0]
        if magic != MAGIC:
            # 可能 footer 大小不一样,试试其他方式
            print(f"  Warning: magic mismatch 0x{magic:08X}, expected 0x{MAGIC:08X}")
            return entries
        
        version = struct.unpack_from('<I', footer_data, 4)[0]
        index_offset = struct.unpack_from('<Q', footer_data, 8)[0]
        index_size = struct.unpack_from('<Q', footer_data, 16)[0]
        
        print(f"  Pak version: {version}, index offset: {index_offset}, index size: {index_size}")
        
        # 读取索引
        f.seek(index_offset)
        index_data = f.read(index_size)
        
        # 索引可能是 AES 加密的
        if len(index_data) % AES_BLOCK_SIZE == 0 and aes_key:
            try:
                index_data = aes_ecb_decrypt(index_data, aes_key)
            except Exception as e:
                print(f"  AES decrypt failed: {e}")
                return entries
        
        # 解析索引 (FPakFile::FEntryTable)
        # MountPoint(字符串) + EntryCount(4) + entries...
        pos = 0
        
        # Mount point: 字符串(先读长度)
        mount_point_len = struct.unpack_from('<I', index_data, pos)[0]
        pos += 4
        mount_point = index_data[pos:pos+mount_point_len].decode('utf-8', errors='ignore')
        pos += mount_point_len
        print(f"  Mount point: {mount_point}")
        
        entry_count = struct.unpack_from('<I', index_data, pos)[0]
        pos += 4
        print(f"  Entry count: {entry_count}")
        
        for i in range(entry_count):
            if pos >= len(index_data):
                break
            
            # 文件名: 先读长度
            name_len = struct.unpack_from('<I', index_data, pos)[0]
            pos += 4
            name = index_data[pos:pos+name_len].decode('utf-8', errors='ignore').rstrip('\x00')
            pos += name_len
            
            if pos + 32 > len(index_data):
                break
            
            # FPakEntry: Offset(8) + CompressedSize(8) + UncompressedSize(8) + 
            # CompressionMethodIndex(4) + ...  实际字段更多更复杂
            offset = struct.unpack_from('<Q', index_data, pos)[0]
            comp_size = struct.unpack_from('<Q', index_data, pos+8)[0]
            uncomp_size = struct.unpack_from('<Q', index_data, pos+16)[0]
            comp_method = struct.unpack_from('<I', index_data, pos+24)[0]
            
            entries[name] = (offset, comp_size, uncomp_size, comp_method)
            pos += 32  # 粗略估计,实际可能不同
    
    return entries


def extract_file(pak_path, offset, comp_size, uncomp_size, comp_method, aes_key):
    """从 pak 中提取单个文件"""
    with open(pak_path, 'rb') as f:
        f.seek(offset)
        data = f.read(comp_size)
    
    # AES 解密
    if aes_key and len(data) >= AES_BLOCK_SIZE and len(data) % AES_BLOCK_SIZE == 0:
        try:
            data = aes_ecb_decrypt(data, aes_key)
        except:
            pass
    
    # 解压
    if comp_method == COMPRESSION_NONE:
        return data[:uncomp_size]
    elif comp_method == COMPRESSION_ZLIB:
        import zlib
        return zlib.decompress(data)[:uncomp_size]
    elif comp_method == COMPRESSION_OODLE:
        print("    Oodle compression not supported in Python extract")
        return None
    else:
        print(f"    Unknown compression method: {comp_method}")
        return None


def main():
    if len(sys.argv) < 4:
        print("用法: python extract_bin.py <paks_dir> <out_dir> <aes_key_hex>")
        print("示例: python extract_bin.py E:\\game\\Paks E:\\rocom-capture\\parsed 0x34254D...")
        sys.exit(1)
    
    paks_dir = sys.argv[1]
    out_dir = sys.argv[2]
    aes_key_hex = sys.argv[3]
    
    if aes_key_hex.startswith('0x'):
        aes_key_hex = aes_key_hex[2:]
    
    aes_key = bytes.fromhex(aes_key_hex)
    print(f"AES key: {aes_key_hex[:16]}...")
    
    # 只关心这些前缀的文件
    target_prefixes = [
        'NRC/Content/ScriptC/Data/Bin/BinDataCompressed/',
        'NRC/Content/ScriptC/Data/Bin/BinConf/',
        'NRC/Content/ScriptC/Data/Bin/BinLocalize/dev_CN/',
        'NRC/Content/ScriptC/Data/PB/',
    ]
    
    # 找所有 pak 文件
    pak_files = sorted(Path(paks_dir).glob('*.pak'))
    print(f"找到 {len(pak_files)} 个 pak 文件")
    
    total_extracted = 0
    
    for pak_file in pak_files:
        print(f"\n处理: {pak_file.name}")
        try:
            entries = read_pak_index(str(pak_file), aes_key)
            print(f"  索引条目: {len(entries)}")
            
            for name, (offset, comp_size, uncomp_size, comp_method) in entries.items():
                # 检查是否是我们需要的文件
                matched = False
                for prefix in target_prefixes:
                    if name.startswith(prefix):
                        matched = True
                        break
                if not matched:
                    continue
                
                # 只提取 .bytes 和 .non 文件
                if not (name.endswith('.bytes') or name.endswith('.non') or name.endswith('.pb')):
                    continue
                
                out_path = Path(out_dir) / name
                out_path.parent.mkdir(parents=True, exist_ok=True)
                
                try:
                    data = extract_file(str(pak_file), offset, comp_size, uncomp_size, comp_method, aes_key)
                    if data is not None:
                        with open(out_path, 'wb') as f:
                            f.write(data)
                        total_extracted += 1
                except Exception as e:
                    print(f"    提取失败 {name}: {e}")
        except Exception as e:
            print(f"  读取索引失败: {e}")
    
    print(f"\n完成! 共提取 {total_extracted} 个文件到 {out_dir}")


if __name__ == '__main__':
    main()
