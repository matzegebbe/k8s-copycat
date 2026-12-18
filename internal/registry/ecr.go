package registry

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	ecr "github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	ctrl "sigs.k8s.io/controller-runtime"
)

type ECRConfig struct {
	AccountID     string
	Region        string
	RepoPrefix    string
	CreateRepo    bool
	AssumeRoleArn string
	// LifecyclePolicy contains optional policy JSON applied when repositories are created.
	LifecyclePolicy string
}

type ecrClient struct {
	cfg      ECRConfig
	client   *ecr.Client
	registry string
}

func NewECR(ctx context.Context, cfg ECRConfig) (Target, error) {
	awsCfg, err := awscfg.LoadDefaultConfig(ctx, awscfg.WithRegion(cfg.Region))
	if err != nil {
		return nil, err
	}
	if cfg.AssumeRoleArn != "" {
		stsClient := sts.NewFromConfig(awsCfg)
		provider := stscreds.NewAssumeRoleProvider(stsClient, cfg.AssumeRoleArn)
		awsCfg.Credentials = aws.NewCredentialsCache(provider)
	}
	c := ecr.NewFromConfig(awsCfg)
	reg := fmt.Sprintf("%s.dkr.ecr.%s.amazonaws.com", cfg.AccountID, cfg.Region)
	return &ecrClient{cfg: cfg, client: c, registry: reg}, nil
}

func (c *ecrClient) Registry() string   { return c.registry }
func (c *ecrClient) RepoPrefix() string { return c.cfg.RepoPrefix }
func (c *ecrClient) Insecure() bool     { return false }

func (c *ecrClient) EnsureRepository(ctx context.Context, name string) error {
	log := ctrl.LoggerFrom(ctx).WithValues("repository", name, "registry", c.registry)

	describeInput := &ecr.DescribeRepositoriesInput{RepositoryNames: []string{name}}
	if c.cfg.AccountID != "" {
		describeInput.RegistryId = new(c.cfg.AccountID)
	}

	if _, err := c.client.DescribeRepositories(ctx, describeInput); err == nil {
		log.V(1).Info("repository already exists")
		return nil
	} else {
		if c.cfg.CreateRepo && isRepositoryNotFound(err) {
			log.Info("creating repository")
			createInput := &ecr.CreateRepositoryInput{RepositoryName: new(name)}
			if c.cfg.AccountID != "" {
				createInput.RegistryId = new(c.cfg.AccountID)
			}
			if _, createErr := c.client.CreateRepository(ctx, createInput); createErr != nil {
				log.Error(createErr, "failed to create repository")
				return createErr
			}
			log.Info("repository created")
			policy := strings.TrimSpace(c.cfg.LifecyclePolicy)
			if policy != "" {
				putInput := &ecr.PutLifecyclePolicyInput{
					RepositoryName:      new(name),
					LifecyclePolicyText: new(policy),
				}
				if c.cfg.AccountID != "" {
					putInput.RegistryId = new(c.cfg.AccountID)
				}
				if _, putErr := c.client.PutLifecyclePolicy(ctx, putInput); putErr != nil {
					log.Error(putErr, "failed to apply lifecycle policy")
					return putErr
				}
				log.Info("applied lifecycle policy")
			}
			return nil
		}
		log.Error(err, "failed to describe repository")
		return err
	}
}

func isRepositoryNotFound(err error) bool {
	_, ok := errors.AsType[*types.RepositoryNotFoundException](err)
	return ok || strings.Contains(err.Error(), "RepositoryNotFound")
}

func (c *ecrClient) BasicAuth(ctx context.Context) (username, password string, err error) {
	log := ctrl.LoggerFrom(ctx).WithValues("registry", c.registry)

	out, err := c.client.GetAuthorizationToken(ctx, &ecr.GetAuthorizationTokenInput{})
	if err != nil {
		log.Error(err, "failed to get authorization token")
		return "", "", err
	}
	if len(out.AuthorizationData) == 0 {
		noDataErr := fmt.Errorf("no ECR auth data")
		log.Error(noDataErr, "received empty authorization data")
		return "", "", noDataErr
	}
	return decodeECRToken(out.AuthorizationData[0].AuthorizationToken)
}

func decodeECRToken(token *string) (string, string, error) {
	if token == nil {
		return "", "", errors.New("missing ECR authorization token")
	}
	decoded, err := base64.StdEncoding.DecodeString(*token)
	if err != nil {
		return "", "", fmt.Errorf("decode ECR authorization token: %w", err)
	}
	user, password, ok := strings.Cut(string(decoded), ":")
	if !ok || user == "" || password == "" {
		return "", "", errors.New("invalid ECR authorization token format")
	}
	return user, password, nil
}
