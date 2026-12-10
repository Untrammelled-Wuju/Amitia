package acquisition

import (
	"crypto/ed25519"
	"fmt"
	"strings"
)

// ReleaseSignatureVerifier 校验发布身份与签名是否匹配且由可信密钥签发。
// ReleaseRegistry.VerifyRelease 直接满足该类型，便于快照事务在无注册表依赖时复用。
type ReleaseSignatureVerifier func(identity ArtifactIdentity, signature ReleaseSignature) error

// VerifyRelease 校验任意发布身份的签名：密钥必须受信、签名摘要必须等于身份摘要、
// ed25519 验签必须通过。它不要求记录已注册，供 staged 包在写入前把关。
func (r *ReleaseRegistry) VerifyRelease(identity ArtifactIdentity, signature ReleaseSignature) error {
	if r == nil {
		return fmt.Errorf("%w: registry is nil", ErrReleaseInvalid)
	}
	if strings.TrimSpace(identity.Namespace) == "" || strings.TrimSpace(identity.Name) == "" || strings.TrimSpace(identity.Version) == "" {
		return fmt.Errorf("%w: incomplete artifact identity", ErrReleaseInvalid)
	}
	if strings.TrimSpace(identity.ArtifactHash) == "" {
		return fmt.Errorf("%w: artifact=%s hash is empty", ErrReleaseInvalid, releaseKey(identity))
	}
	if strings.TrimSpace(signature.KeyID) == "" || len(signature.Signature) == 0 {
		return fmt.Errorf("%w: artifact=%s", ErrReleaseUnsigned, releaseKey(identity))
	}
	public, trusted := r.trusted[signature.KeyID]
	if !trusted {
		return fmt.Errorf("%w: key=%q", ErrReleaseUntrustedKey, signature.KeyID)
	}
	expected := identity.IdentityDigest()
	if signature.Digest != expected {
		return fmt.Errorf("%w: artifact=%s signed=%s expected=%s", ErrReleaseDigestMismatch, releaseKey(identity), signature.Digest, expected)
	}
	if len(signature.Signature) != ed25519.SignatureSize || !ed25519.Verify(public, []byte(expected), signature.Signature) {
		return fmt.Errorf("%w: artifact=%s key=%s", ErrReleaseSignature, releaseKey(identity), signature.KeyID)
	}
	return nil
}

// SignCandidatePackage 用完整包摘要签发候选包。签名绑定的是覆盖 manifest、入口、
// 依赖锁与全部文件的摘要，而不是只覆盖 manifest 字节。
func SignCandidatePackage(pkg *CandidatePackage, registry *ReleaseRegistry, keyID string) (ReleaseSignature, error) {
	if pkg == nil {
		return ReleaseSignature{}, fmt.Errorf("%w: candidate package is nil", ErrCandidatePackageInvalid)
	}
	identity, err := pkg.ArtifactIdentity()
	if err != nil {
		return ReleaseSignature{}, err
	}
	signature, err := registry.Sign(identity, keyID)
	if err != nil {
		return ReleaseSignature{}, err
	}
	if signature.Digest != identity.IdentityDigest() {
		return ReleaseSignature{}, fmt.Errorf("%w: artifact=%s signed digest does not cover package", ErrReleaseDigestMismatch, releaseKey(identity))
	}
	return signature, nil
}

// VerifyCandidatePackageSignature 重算包摘要并核对已注册发布记录，确保消费者看到
// 的签名与当前包内容一致；包被篡改或换了版本即失败。
func VerifyCandidatePackageSignature(pkg *CandidatePackage, registry *ReleaseRegistry) error {
	if registry == nil {
		return fmt.Errorf("%w: release registry is nil", ErrReleaseInvalid)
	}
	identity, err := pkg.ArtifactIdentity()
	if err != nil {
		return err
	}
	record, found := registry.Lookup(identity.Namespace, identity.Name, identity.Version)
	if !found {
		return fmt.Errorf("%w: artifact=%s", ErrReleaseNotRegistered, releaseKey(identity))
	}
	if record.Identity.ArtifactHash != identity.ArtifactHash {
		return fmt.Errorf("%w: artifact=%s registered=%s current=%s", ErrReleaseDigestMismatch, releaseKey(identity), record.Identity.ArtifactHash, identity.ArtifactHash)
	}
	if record.Revoked {
		return fmt.Errorf("%w: artifact=%s reason=%s", ErrReleaseRevoked, releaseKey(identity), record.RevocationReason)
	}
	return registry.Publish(identity.Namespace, identity.Name, identity.Version)
}
