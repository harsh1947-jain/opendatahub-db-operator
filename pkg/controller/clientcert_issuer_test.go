/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller_test

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	infraApi "github.com/opendatahub-io/opendatahub-db-operator/api/infrastructure/v1alpha1"
	"github.com/opendatahub-io/opendatahub-db-operator/pkg/controller"
	"github.com/opendatahub-io/opendatahub-db-operator/pkg/controller/claimerrors"
	"github.com/opendatahub-io/opendatahub-db-operator/pkg/postgres"
	"github.com/opendatahub-io/opendatahub-db-operator/pkg/resources/gvk"
)

const testOperatorNamespace = "odh-db-operator-system"

func TestResolveClientCertificateIssuer_Internal(t *testing.T) {
	g := NewWithT(t)

	provider := &infraApi.DatabaseProvider{
		ObjectMeta: metav1.ObjectMeta{Name: "rhai-db"},
		Spec: infraApi.DatabaseProviderSpec{
			Type: infraApi.ProviderTypeInternal,
			Internal: &infraApi.InternalProviderSpec{
				Namespace:  "opendatahub-db",
				TLS:        &infraApi.InternalProviderTLSSpec{},
				ClientAuth: &infraApi.InternalProviderClientAuthSpec{},
			},
		},
	}

	got, err := controller.ResolveClientCertificateIssuer(provider, testOperatorNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(got.Namespace).To(Equal("opendatahub-db"))
	g.Expect(got.IssuerRef.Name).To(Equal("rhai-db-client-ca"))
	g.Expect(got.IssuerRef.Kind).To(Equal("Issuer"))
	g.Expect(got.IssuerRef.Group).To(Equal("cert-manager.io"))
}

func TestResolveClientCertificateIssuer_InternalUsesOperatorNamespace(t *testing.T) {
	g := NewWithT(t)

	provider := &infraApi.DatabaseProvider{
		ObjectMeta: metav1.ObjectMeta{Name: "rhai-db"},
		Spec: infraApi.DatabaseProviderSpec{
			Type: infraApi.ProviderTypeInternal,
			Internal: &infraApi.InternalProviderSpec{
				TLS:        &infraApi.InternalProviderTLSSpec{},
				ClientAuth: &infraApi.InternalProviderClientAuthSpec{},
			},
		},
	}

	got, err := controller.ResolveClientCertificateIssuer(provider, testOperatorNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(got.Namespace).To(Equal(testOperatorNamespace))
	g.Expect(got.IssuerRef.Name).To(Equal("rhai-db-client-ca"))
}

func TestResolveClientCertificateIssuer_External(t *testing.T) {
	g := NewWithT(t)

	provider := &infraApi.DatabaseProvider{
		ObjectMeta: metav1.ObjectMeta{Name: "shared-pg"},
		Spec: infraApi.DatabaseProviderSpec{
			Type: infraApi.ProviderTypeExternal,
			External: &infraApi.ExternalProviderSpec{
				ClientAuth: &infraApi.ExternalProviderClientAuthSpec{
					IssuerRef: infraApi.CertManagerIssuerRef{Name: "pg-client-ca"},
				},
			},
		},
	}

	got, err := controller.ResolveClientCertificateIssuer(provider, testOperatorNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(got.Namespace).To(Equal(testOperatorNamespace),
		"External claim Certificates are created in the operator namespace")
	g.Expect(got.IssuerRef.Name).To(Equal("pg-client-ca"))
	g.Expect(got.IssuerRef.Kind).To(Equal("Issuer"))
	g.Expect(got.IssuerRef.Group).To(Equal("cert-manager.io"))
}

func TestResolveClientCertificateIssuer_ExternalPreservesKindAndGroup(t *testing.T) {
	g := NewWithT(t)

	provider := &infraApi.DatabaseProvider{
		ObjectMeta: metav1.ObjectMeta{Name: "shared-pg"},
		Spec: infraApi.DatabaseProviderSpec{
			Type: infraApi.ProviderTypeExternal,
			External: &infraApi.ExternalProviderSpec{
				ClientAuth: &infraApi.ExternalProviderClientAuthSpec{
					IssuerRef: infraApi.CertManagerIssuerRef{
						Name:  "cluster-client-ca",
						Kind:  "ClusterIssuer",
						Group: "cert-manager.io",
					},
				},
			},
		},
	}

	got, err := controller.ResolveClientCertificateIssuer(provider, testOperatorNamespace)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(got.IssuerRef.Kind).To(Equal("ClusterIssuer"))
	g.Expect(got.IssuerRef.Name).To(Equal("cluster-client-ca"))
	g.Expect(got.Namespace).To(Equal(testOperatorNamespace))
}

func TestResolveClientCertificateIssuer_Unsupported(t *testing.T) {
	cases := []struct {
		name     string
		provider *infraApi.DatabaseProvider
		detail   string
	}{
		{
			name:     "nil provider",
			provider: nil,
			detail:   "no DatabaseProvider is bound",
		},
		{
			name: "internal without clientAuth",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "rhai-db"},
				Spec: infraApi.DatabaseProviderSpec{
					Type:     infraApi.ProviderTypeInternal,
					Internal: &infraApi.InternalProviderSpec{TLS: &infraApi.InternalProviderTLSSpec{}},
				},
			},
			detail: "spec.internal.clientAuth is not set",
		},
		{
			name: "internal without TLS",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "rhai-db"},
				Spec: infraApi.DatabaseProviderSpec{
					Type: infraApi.ProviderTypeInternal,
					Internal: &infraApi.InternalProviderSpec{
						ClientAuth: &infraApi.InternalProviderClientAuthSpec{},
					},
				},
			},
			detail: "server TLS is not enabled",
		},
		{
			name: "internal without spec.internal",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "rhai-db"},
				Spec:       infraApi.DatabaseProviderSpec{Type: infraApi.ProviderTypeInternal},
			},
			detail: "spec.internal is required",
		},
		{
			name: "external without clientAuth",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "shared-pg"},
				Spec: infraApi.DatabaseProviderSpec{
					Type:     infraApi.ProviderTypeExternal,
					External: &infraApi.ExternalProviderSpec{},
				},
			},
			detail: "spec.external.clientAuth is not set",
		},
		{
			name: "external without issuer name",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "shared-pg"},
				Spec: infraApi.DatabaseProviderSpec{
					Type: infraApi.ProviderTypeExternal,
					External: &infraApi.ExternalProviderSpec{
						ClientAuth: &infraApi.ExternalProviderClientAuthSpec{},
					},
				},
			},
			detail: "spec.external.clientAuth.issuerRef.name is required",
		},
		{
			name: "external without spec.external",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "shared-pg"},
				Spec:       infraApi.DatabaseProviderSpec{Type: infraApi.ProviderTypeExternal},
			},
			detail: "spec.external is required",
		},
		{
			name: "unknown provider type",
			provider: &infraApi.DatabaseProvider{
				ObjectMeta: metav1.ObjectMeta{Name: "odd"},
				Spec:       infraApi.DatabaseProviderSpec{Type: "SomethingElse"},
			},
			detail: `unsupported provider type "SomethingElse"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := NewWithT(t)
			_, err := controller.ResolveClientCertificateIssuer(tc.provider, testOperatorNamespace)
			providerName := ""
			if tc.provider != nil {
				providerName = tc.provider.Name
			}
			g.Expect(err).To(MatchError(claimerrors.ClientCertificateNotSupported{
				Provider: providerName,
				Detail:   tc.detail,
			}))
		})
	}
}

func TestRequireClientCertificateServerTrust(t *testing.T) {
	t.Run("ready with server CA", func(t *testing.T) {
		g := NewWithT(t)
		g.Expect(controller.RequireClientCertificateServerTrust("rhai-db", postgres.Config{
			SSLRootCert: "-----BEGIN CERTIFICATE-----\nca\n-----END CERTIFICATE-----",
		})).To(Succeed())
	})
	t.Run("not ready without server CA", func(t *testing.T) {
		g := NewWithT(t)
		err := controller.RequireClientCertificateServerTrust("rhai-db", postgres.Config{
			SSLMode: postgres.SSLModeRequire,
		})
		g.Expect(err).To(MatchError(claimerrors.ClientCertificateTLSNotReady{Provider: "rhai-db"}))
	})
}

func TestGetClientCertificateIssuer(t *testing.T) {
	t.Run("namespaced Issuer found", func(t *testing.T) {
		g := NewWithT(t)
		cli := fake.NewClientBuilder().Build()
		issuerObj := certManagerObject(gvk.CertManagerIssuer, "rhai-db-client-ca", "opendatahub-db")
		g.Expect(cli.Create(context.Background(), issuerObj)).To(Succeed())

		g.Expect(controller.GetClientCertificateIssuer(context.Background(), cli, controller.ClientCertificateIssuer{
			Namespace: "opendatahub-db",
			IssuerRef: infraApi.CertManagerIssuerRef{
				Name:  "rhai-db-client-ca",
				Kind:  gvk.CertManagerIssuer.Kind,
				Group: gvk.CertManagerIssuer.Group,
			},
		})).To(Succeed())
	})

	t.Run("namespaced Issuer not found", func(t *testing.T) {
		g := NewWithT(t)
		cli := fake.NewClientBuilder().Build()
		err := controller.GetClientCertificateIssuer(context.Background(), cli, controller.ClientCertificateIssuer{
			Namespace: "opendatahub-db",
			IssuerRef: infraApi.CertManagerIssuerRef{
				Name:  "missing",
				Kind:  gvk.CertManagerIssuer.Kind,
				Group: gvk.CertManagerIssuer.Group,
			},
		})
		g.Expect(err).To(MatchError(claimerrors.IssuerNotFound{
			Name:      "missing",
			Namespace: "opendatahub-db",
			Kind:      "Issuer",
		}))
	})

	t.Run("ClusterIssuer found", func(t *testing.T) {
		g := NewWithT(t)
		cli := fake.NewClientBuilder().Build()
		clusterIssuerGVK := schema.GroupVersionKind{
			Group: gvk.CertManagerIssuer.Group, Version: gvk.CertManagerIssuer.Version, Kind: "ClusterIssuer",
		}
		g.Expect(cli.Create(context.Background(), certManagerObject(
			clusterIssuerGVK, "cluster-client-ca", "",
		))).To(Succeed())

		g.Expect(controller.GetClientCertificateIssuer(context.Background(), cli, controller.ClientCertificateIssuer{
			Namespace: testOperatorNamespace,
			IssuerRef: infraApi.CertManagerIssuerRef{
				Name:  "cluster-client-ca",
				Kind:  "ClusterIssuer",
				Group: gvk.CertManagerIssuer.Group,
			},
		})).To(Succeed())
	})

	t.Run("ClusterIssuer not found is cluster-scoped", func(t *testing.T) {
		g := NewWithT(t)
		cli := fake.NewClientBuilder().Build()
		err := controller.GetClientCertificateIssuer(context.Background(), cli, controller.ClientCertificateIssuer{
			Namespace: testOperatorNamespace,
			IssuerRef: infraApi.CertManagerIssuerRef{
				Name:  "cluster-client-ca",
				Kind:  "ClusterIssuer",
				Group: gvk.CertManagerIssuer.Group,
			},
		})
		g.Expect(err).To(MatchError(claimerrors.IssuerNotFound{
			Name: "cluster-client-ca",
			Kind: "ClusterIssuer",
		}))
	})
}

func TestDesiredClientCertificate(t *testing.T) {
	g := NewWithT(t)

	uid := types.UID("550e8400-e29b-41d4-a716-446655440000")
	claim := &infraApi.DatabaseClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "analytics", Namespace: "app", UID: uid},
		Spec: infraApi.DatabaseClaimSpec{
			Auth: &infraApi.DatabaseClaimAuthSpec{Method: infraApi.DatabaseClaimAuthClientCertificate},
		},
	}
	issuer := controller.ClientCertificateIssuer{
		Namespace: "opendatahub-db",
		IssuerRef: infraApi.CertManagerIssuerRef{Name: "rhai-db-client-ca"},
	}

	cert := controller.DesiredClientCertificate(claim, issuer)
	g.Expect(cert).NotTo(BeNil())
	g.Expect(cert.GetAPIVersion()).To(Equal("cert-manager.io/v1"))
	g.Expect(cert.GetKind()).To(Equal("Certificate"))
	g.Expect(cert.GetName()).To(Equal("cc-550e8400-e29b-41d4-a716-446655440000"))
	g.Expect(cert.GetNamespace()).To(Equal("opendatahub-db"))
	g.Expect(cert.GetOwnerReferences()).To(BeEmpty())
	g.Expect(cert.GetLabels()).To(HaveKeyWithValue("app.opendatahub.io/db-operator", "true"))
	g.Expect(cert.GetLabels()).To(HaveKeyWithValue("db.infrastructure.opendatahub.io/claim-namespace", "app"))
	g.Expect(cert.GetLabels()).To(HaveKeyWithValue("db.infrastructure.opendatahub.io/claim-uid", string(uid)))
	g.Expect(cert.GetLabels()).NotTo(HaveKey("db.infrastructure.opendatahub.io/claim-name"))
	g.Expect(cert.GetAnnotations()).To(HaveKeyWithValue("db.infrastructure.opendatahub.io/claim-name", "analytics"))

	secretName, _, err := unstructured.NestedString(cert.Object, "spec", "secretName")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(secretName).To(Equal(cert.GetName()))

	commonName, _, err := unstructured.NestedString(cert.Object, "spec", "commonName")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(commonName).To(Equal("c_550e8400_e29b_41d4_a716_446655440000"))

	uris, _, err := unstructured.NestedStringSlice(cert.Object, "spec", "uris")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(uris).To(Equal([]string{"urn:opendatahub:databaseclaim:" + string(uid)}))

	usages, _, err := unstructured.NestedStringSlice(cert.Object, "spec", "usages")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(usages).To(Equal([]string{"client auth"}))

	rotation, _, err := unstructured.NestedString(cert.Object, "spec", "privateKey", "rotationPolicy")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(rotation).To(Equal("Always"))

	issuerName, _, err := unstructured.NestedString(cert.Object, "spec", "issuerRef", "name")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(issuerName).To(Equal("rhai-db-client-ca"))
	issuerKind, _, err := unstructured.NestedString(cert.Object, "spec", "issuerRef", "kind")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(issuerKind).To(Equal("Issuer"))
	issuerGroup, _, err := unstructured.NestedString(cert.Object, "spec", "issuerRef", "group")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(issuerGroup).To(Equal("cert-manager.io"))

	secretLabels, _, err := unstructured.NestedStringMap(cert.Object, "spec", "secretTemplate", "labels")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(secretLabels).To(Equal(cert.GetLabels()))
	secretAnnotations, _, err := unstructured.NestedStringMap(cert.Object, "spec", "secretTemplate", "annotations")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(secretAnnotations).To(Equal(cert.GetAnnotations()))
}

func TestValidateClientCertificatePair_EmptyIsNotReady(t *testing.T) {
	g := NewWithT(t)
	g.Expect(controller.ValidateClientCertificatePair(nil, nil, "role")).
		To(MatchError(claimerrors.CertificateNotReady{}))
}

func TestDesiredClientCertificate_IncompleteInput(t *testing.T) {
	g := NewWithT(t)

	claim := &infraApi.DatabaseClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "analytics", Namespace: "app", UID: "550e8400-e29b-41d4-a716-446655440000"},
	}
	issuer := controller.ClientCertificateIssuer{
		Namespace: "opendatahub-db",
		IssuerRef: infraApi.CertManagerIssuerRef{Name: "rhai-db-client-ca"},
	}

	g.Expect(controller.DesiredClientCertificate(nil, issuer)).To(BeNil())
	noUID := &infraApi.DatabaseClaim{ObjectMeta: metav1.ObjectMeta{Name: "analytics"}}
	g.Expect(controller.DesiredClientCertificate(noUID, issuer)).To(BeNil())
	g.Expect(controller.DesiredClientCertificate(claim, controller.ClientCertificateIssuer{
		IssuerRef: infraApi.CertManagerIssuerRef{Name: "rhai-db-client-ca"},
	})).To(BeNil())
	g.Expect(controller.DesiredClientCertificate(claim, controller.ClientCertificateIssuer{
		Namespace: "opendatahub-db",
	})).To(BeNil())
}

func certManagerObject(kind schema.GroupVersionKind, name, namespace string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	obj.SetGroupVersionKind(kind)
	obj.SetName(name)
	if namespace != "" {
		obj.SetNamespace(namespace)
	}
	return obj
}
