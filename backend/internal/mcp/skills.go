package mcp

import (
	"context"
	"runtime/debug"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/skills"
)

const skillExtension = "io.modelcontextprotocol/skills"

type listSkillsParams struct {
	sdkmcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type getSkillParams struct {
	sdkmcp.ParamsBase
	URI string `json:"uri"`
}

type skillResult struct {
	sdkmcp.ResultBase
	sdkmcp.Cacheable
	ResultType string         `json:"resultType"`
	Skills     []skills.Skill `json:"skills,omitempty"`
	Skill      *skills.Skill  `json:"skill,omitempty"`
}

// Custom methods do not receive the SDK's standard cache and result defaults.
func newSkillResult() *skillResult {
	return &skillResult{ResultType: "complete", Cacheable: sdkmcp.Cacheable{CacheScope: "private", TTLMs: 0}}
}

func recoverSkillRequest(err *error) {
	if recovered := recover(); recovered != nil {
		log.Error().Interface("panic", recovered).Bytes("stack", debug.Stack()).Msg("MCP skill request panicked")
		*err = &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "internal error reading skills"}
	}
}

func listSkills(_ context.Context, _ *sdkmcp.ServerSession, params *listSkillsParams) (_ *skillResult, err error) {
	defer recoverSkillRequest(&err)
	// The entire catalog fits on one page. We never issue continuation tokens.
	if params != nil && params.Cursor != "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid skills cursor"}
	}
	result := newSkillResult()
	result.Skills = skills.Catalog()
	return result, nil
}

func getSkill(_ context.Context, _ *sdkmcp.ServerSession, params *getSkillParams) (_ *skillResult, err error) {
	defer recoverSkillRequest(&err)
	if params != nil {
		for _, skill := range skills.Catalog() {
			if params.URI == skill.URI {
				result := newSkillResult()
				result.Skill = &skill
				return result, nil
			}
		}
	}
	return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "expected a known skill entry URI"}
}

func registerSkills(server *sdkmcp.Server) {
	// The SDK rejects registration only if a method shadows a built-in method.
	if err := sdkmcp.AddReceivingCustomMethod(server, "skills/list", listSkills); err != nil {
		panic(err)
	}
	if err := sdkmcp.AddReceivingCustomMethod(server, "skills/get", getSkill); err != nil {
		panic(err)
	}
	for _, skill := range skills.Catalog() {
		for _, file := range skill.Resources {
			name, desc := file.Path, "Shared Homebox inventory conventions"
			if file.URI == skill.URI {
				name, desc = skill.Frontmatter.Name, skill.Frontmatter.Description
			}
			server.AddResource(&sdkmcp.Resource{
				URI: file.URI, Name: name, Description: desc, MIMEType: "text/markdown", Size: int64(file.Size),
			}, func(context.Context, *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
				// The SDK annotates the result and contents in place.
				return &sdkmcp.ReadResourceResult{
					Cacheable: sdkmcp.Cacheable{CacheScope: "private", TTLMs: 0},
					Contents:  []*sdkmcp.ResourceContents{{URI: file.URI, MIMEType: "text/markdown", Text: file.Text}},
				}, nil
			})
		}
	}
}
