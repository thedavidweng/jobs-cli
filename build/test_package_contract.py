import io
import stat
import tarfile
import unittest
import warnings
import zipfile

from package_contract import archive_layout, require_architectures, verify_linkage


def tar_fixture(mode=0o755, name="jobs-cli", extra=None):
    output = io.BytesIO()
    with tarfile.open(fileobj=output, mode="w:gz") as archive:
        info = tarfile.TarInfo(name)
        info.mode = mode
        info.size = 1
        archive.addfile(info, io.BytesIO(b"x"))
        if extra:
            archive.addfile(extra, io.BytesIO(b"x" * extra.size))
    output.seek(0)
    return output


def zip_fixture(name="jobs-cli.exe", extra=None):
    output = io.BytesIO()
    with zipfile.ZipFile(output, "w") as archive:
        archive.writestr(name, b"x")
        if extra:
            with warnings.catch_warnings():
                warnings.simplefilter("ignore", UserWarning)
                archive.writestr(extra, b"x")
    output.seek(0)
    return output


class PackageContractTests(unittest.TestCase):
    def test_tar_permission_preserved(self):
        self.assertEqual(archive_layout(tar_fixture(), False)["jobs-cli"], ("file", 0o755))

    def test_tar_missing_execute_bit(self):
        with self.assertRaisesRegex(ValueError, "permissions"):
            archive_layout(tar_fixture(mode=0o644), False)

    def test_tar_traversal(self):
        with self.assertRaisesRegex(ValueError, "unsafe archive path"):
            archive_layout(tar_fixture(name="../jobs-cli"), False)

    def test_tar_nested_executable(self):
        with self.assertRaisesRegex(ValueError, "not at archive root"):
            archive_layout(tar_fixture(name="nested/jobs-cli"), False)

    def test_tar_duplicate(self):
        item = tarfile.TarInfo("./jobs-cli")
        with self.assertRaisesRegex(ValueError, "duplicate"):
            archive_layout(tar_fixture(extra=item), False)

    def test_tar_link(self):
        item = tarfile.TarInfo("link")
        item.type = tarfile.SYMTYPE
        item.linkname = "../outside"
        with self.assertRaisesRegex(ValueError, "unsupported archive member type"):
            archive_layout(tar_fixture(extra=item), False)

    def test_tar_missing_binary(self):
        with self.assertRaisesRegex(ValueError, "exactly one"):
            archive_layout(tar_fixture(name="README.md"), False)

    def test_zip_regular(self):
        self.assertEqual(archive_layout(zip_fixture(), True)["jobs-cli.exe"][0], "file")

    def test_zip_escape(self):
        with self.assertRaisesRegex(ValueError, "unsafe archive path"):
            archive_layout(zip_fixture(name="C:/jobs-cli.exe"), True)

    def test_zip_nested_executable(self):
        with self.assertRaisesRegex(ValueError, "not at archive root"):
            archive_layout(zip_fixture(name="nested/jobs-cli.exe"), True)

    def test_zip_windows_alternate_stream(self):
        with self.assertRaisesRegex(ValueError, "unsafe archive path"):
            archive_layout(zip_fixture(extra="dir/file:stream"), True)

    def test_zip_symlink(self):
        item = zipfile.ZipInfo("link")
        item.create_system = 3
        item.external_attr = (stat.S_IFLNK | 0o777) << 16
        with self.assertRaisesRegex(ValueError, "unsupported archive member type"):
            archive_layout(zip_fixture(extra=item), True)

    def test_zip_duplicate(self):
        with self.assertRaisesRegex(ValueError, "duplicate"):
            archive_layout(zip_fixture(extra="jobs-cli.exe"), True)

    def test_architecture_sets(self):
        require_architectures("arm64\n", ("arm64",))
        require_architectures("x86_64 arm64\n", ("x86_64", "arm64"))

    def test_architecture_missing(self):
        with self.assertRaisesRegex(ValueError, "architectures"):
            require_architectures("arm64", ("x86_64", "arm64"))

    def test_architecture_duplicate(self):
        with self.assertRaisesRegex(ValueError, "architectures"):
            require_architectures("arm64 arm64", ("x86_64", "arm64"))

    def test_architecture_extra(self):
        with self.assertRaisesRegex(ValueError, "architectures"):
            require_architectures("arm64 x86_64", ("arm64",))

    def test_linkage_system(self):
        verify_linkage("binary:\n /usr/lib/libSystem.B.dylib (compatibility version 1.0.0, current version 1.0.0)\n", "")

    def test_linkage_non_system(self):
        with self.assertRaisesRegex(ValueError, "non-system dylib"):
            verify_linkage("binary:\n @rpath/libthird.dylib (compatibility version 1.0.0, current version 1.0.0)\n", "")

    def test_rpath(self):
        with self.assertRaisesRegex(ValueError, "LC_RPATH"):
            verify_linkage("binary:\n", "Load command 1\n cmd LC_RPATH\n")


if __name__ == "__main__":
    unittest.main()
